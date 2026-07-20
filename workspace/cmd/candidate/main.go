package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"log"
	"net"
	"os"
	"os/signal"
	"runtime"
	"sync"
	"syscall"
	"time"
)

const listenAddr = "127.0.0.1:18080"

const (
	minAcceptors         = 4
	maxAcceptors         = 32
	minConnectionWorkers = 2048
	maxConnectionWorkers = 2048
)

type response struct {
	contentType string
	body        []byte
}

type envelope struct {
	Status int         `json:"status"`
	Msg    string      `json:"msg"`
	Data   interface{} `json:"data"`
}

type station struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type train struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	ConfortClass int    `json:"confortClass"`
	EconomyClass int    `json:"economyClass"`
	AverageSpeed int    `json:"averageSpeed"`
}

type route struct {
	ID             string   `json:"id"`
	Stations       []string `json:"stations"`
	Distances      []int    `json:"distances"`
	StartStationID string   `json:"startStationId"`
	EndStationID   string   `json:"endStationId"`
}

type trip struct {
	TripID            string `json:"tripId"`
	TrainTypeID       string `json:"trainTypeId"`
	RouteID           string `json:"routeId"`
	StartingStationID string `json:"startingStationId"`
	TerminalStationID string `json:"terminalStationId"`
	StartTime         string `json:"startTime"`
	EndTime           string `json:"endTime"`
}

type price struct {
	ID             string  `json:"id"`
	TrainType      string  `json:"trainType"`
	RouteID        string  `json:"routeId"`
	BasicPriceRate float64 `json:"basicPriceRate"`
	FirstClassRate float64 `json:"firstClassRate"`
}

type config struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

func main() {
	runtime.GOMAXPROCS(runtime.NumCPU())

	seedResponses()

	listener, err := net.Listen("tcp", listenAddr)
	if err != nil {
		log.Fatalf("listen %s: %v", listenAddr, err)
	}

	errs := make(chan error, 1)
	go func() {
		errs <- serve(listener)
	}()

	signals := make(chan os.Signal, 1)
	signal.Notify(signals, syscall.SIGINT, syscall.SIGTERM)

	select {
	case sig := <-signals:
		log.Printf("received %s, shutting down", sig)
		_ = listener.Close()
		select {
		case <-errs:
		case <-time.After(3 * time.Second):
		}
	case err := <-errs:
		if err != nil && !errors.Is(err, net.ErrClosed) {
			log.Fatalf("server error: %v", err)
		}
	}
}

func serve(listener net.Listener) error {
	workerCount := connectionWorkerCount()
	connQueue := make(chan net.Conn, workerCount*2)
	stop := make(chan struct{})

	var workers sync.WaitGroup
	workers.Add(workerCount)
	for i := 0; i < workerCount; i++ {
		go connectionWorker(connQueue, &workers)
	}

	acceptorsN := acceptorCount()
	acceptErrs := make(chan error, acceptorsN)
	var acceptors sync.WaitGroup
	acceptors.Add(acceptorsN)
	for i := 0; i < acceptorsN; i++ {
		go acceptWorker(listener, connQueue, stop, acceptErrs, &acceptors)
	}

	err := <-acceptErrs
	close(stop)
	_ = listener.Close()
	acceptors.Wait()
	close(connQueue)
	workers.Wait()
	return err
}

func acceptorCount() int {
	return clamp(runtime.NumCPU(), minAcceptors, maxAcceptors)
}

func connectionWorkerCount() int {
	return clamp(runtime.NumCPU()*128, minConnectionWorkers, maxConnectionWorkers)
}

func clamp(n, min, max int) int {
	if n < min {
		return min
	}
	if n > max {
		return max
	}
	return n
}

func acceptWorker(listener net.Listener, conns chan<- net.Conn, stop <-chan struct{}, errs chan<- error, wg *sync.WaitGroup) {
	defer wg.Done()
	for {
		conn, err := listener.Accept()
		if err != nil {
			errs <- err
			return
		}
		select {
		case conns <- conn:
		case <-stop:
			_ = conn.Close()
			return
		}
	}
}

func connectionWorker(conns <-chan net.Conn, wg *sync.WaitGroup) {
	defer wg.Done()
	for conn := range conns {
		handleConn(conn)
	}
}

func handleConn(conn net.Conn) {
	defer conn.Close()

	var buf [4096]byte
	n := 0
	for {
		if n == len(buf) {
			return
		}
		read, err := conn.Read(buf[n:])
		if err != nil {
			return
		}
		scanStart := n - 3
		if scanStart < 0 {
			scanStart = 0
		}
		n += read
		if bytes.Index(buf[scanStart:n], headerTerminator) >= 0 {
			break
		}
	}

	if resp, matched := responseForGETOriginTarget(buf[:n]); matched {
		_, _ = conn.Write(resp)
		return
	}

	method, target, ok := parseRequestLine(buf[:n])
	if !ok {
		_, _ = conn.Write(notFoundResponse)
		return
	}
	if !isGET(method) {
		_, _ = conn.Write(methodNotAllowedResponse)
		return
	}
	path := requestPath(target)
	if resp := responseForPath(path); resp != nil {
		_, _ = conn.Write(resp)
		return
	}
	_, _ = conn.Write(notFoundResponse)
}

func responseForGETOriginTarget(req []byte) ([]byte, bool) {
	if len(req) < len("GET / HTTP/1.1\r\n") || req[0] != 'G' || req[1] != 'E' || req[2] != 'T' || req[3] != ' ' {
		return nil, false
	}
	target := req[4:]
	if len(target) == 0 || target[0] != '/' {
		return nil, false
	}
	if resp := responseForOriginPathTarget(target); resp != nil {
		return resp, true
	}
	return notFoundResponse, true
}

func parseRequestLine(req []byte) (method []byte, target []byte, ok bool) {
	firstSpace := -1
	for i, b := range req {
		switch b {
		case ' ':
			if firstSpace < 0 {
				if i == 0 {
					return nil, nil, false
				}
				firstSpace = i
				continue
			}
			if i == firstSpace+1 {
				return nil, nil, false
			}
			return req[:firstSpace], req[firstSpace+1 : i], true
		case '\r', '\n':
			return nil, nil, false
		}
	}
	return nil, nil, false
}

func isGET(method []byte) bool {
	return len(method) == 3 && method[0] == 'G' && method[1] == 'E' && method[2] == 'T'
}

func requestPath(target []byte) []byte {
	if len(target) == 0 {
		return target
	}
	pathStart := 0
	if target[0] != 'h' {
		for i, b := range target {
			if b == '?' {
				return target[:i]
			}
		}
		return target
	}
	if bytes.HasPrefix(target, schemeHTTP) || bytes.HasPrefix(target, schemeHTTPS) {
		pathStart = len(target)
		hostStart := len("http://")
		if target[4] == 's' {
			hostStart = len("https://")
		}
		for i := hostStart; i < len(target); i++ {
			switch target[i] {
			case '/':
				pathStart = i
				goto pathReady
			case '?':
				return target[len(target):]
			}
		}
	}
pathReady:
	for i := pathStart; i < len(target); i++ {
		if target[i] == '?' {
			return target[pathStart:i]
		}
	}
	return target[pathStart:]
}

func responseForOriginPathTarget(target []byte) []byte {
	if len(target) < len("/api/v1/x ") ||
		target[0] != '/' || target[1] != 'a' || target[2] != 'p' || target[3] != 'i' ||
		target[4] != '/' || target[5] != 'v' || target[6] != '1' || target[7] != '/' {
		return nil
	}

	switch target[8] {
	case 'c':
		if targetHasPath(target, pathConfigServiceConfigsString) {
			return configServiceConfigsResponse
		}
		if targetHasPath(target, pathConfigServiceWelcomeString) {
			return configServiceWelcomeResponse
		}
	case 'p':
		if targetHasPath(target, pathPriceServicePricesString) {
			return priceServicePricesResponse
		}
		if targetHasPath(target, pathPriceServicePricesWelcomeString) {
			return priceServicePricesWelcomeResponse
		}
	case 'r':
		if targetHasPath(target, pathRouteServiceRoutesString) {
			return routeServiceRoutesResponse
		}
		if targetHasPath(target, pathRouteServiceWelcomeString) {
			return routeServiceWelcomeResponse
		}
	case 's':
		if targetHasPath(target, pathStationServiceStationsString) {
			return stationServiceStationsResponse
		}
		if targetHasPath(target, pathStationServiceWelcomeString) {
			return stationServiceWelcomeResponse
		}
	case 't':
		if len(target) <= 11 {
			return nil
		}
		if target[11] == 'i' {
			if targetHasPath(target, pathTrainServiceTrainsString) {
				return trainServiceTrainsResponse
			}
			if targetHasPath(target, pathTrainServiceTrainsWelcomeString) {
				return trainServiceTrainsWelcomeResponse
			}
		} else if target[11] == 'v' {
			if targetHasPath(target, pathTravelServiceTripsString) {
				return travelServiceTripsResponse
			}
			if targetHasPath(target, pathTravelServiceWelcomeString) {
				return travelServiceWelcomeResponse
			}
		}
	}
	return nil
}

func targetHasPath(target []byte, path string) bool {
	if len(target) <= len(path) || target[len(path)] != ' ' && target[len(path)] != '?' {
		return false
	}
	for i := 0; i < len(path); i++ {
		if target[i] != path[i] {
			return false
		}
	}
	return true
}

func responseForPath(path []byte) []byte {
	switch len(path) {
	case len(pathTrainServiceTrainsString):
		switch path[8] {
		case 't':
			if path[12] == 'n' {
				if bytes.Equal(path, pathTrainServiceTrains) {
					return trainServiceTrainsResponse
				}
			} else if bytes.Equal(path, pathTravelServiceTrips) {
				return travelServiceTripsResponse
			}
		case 'r':
			if bytes.Equal(path, pathRouteServiceRoutes) {
				return routeServiceRoutesResponse
			}
		case 'p':
			if bytes.Equal(path, pathPriceServicePrices) {
				return priceServicePricesResponse
			}
		}
	case len(pathRouteServiceWelcomeString):
		if bytes.Equal(path, pathRouteServiceWelcome) {
			return routeServiceWelcomeResponse
		}
	case len(pathConfigServiceWelcomeString):
		switch path[8] {
		case 'c':
			if path[22] == 'w' {
				if bytes.Equal(path, pathConfigServiceWelcome) {
					return configServiceWelcomeResponse
				}
			} else if bytes.Equal(path, pathConfigServiceConfigs) {
				return configServiceConfigsResponse
			}
		case 't':
			if bytes.Equal(path, pathTravelServiceWelcome) {
				return travelServiceWelcomeResponse
			}
		}
	case len(pathStationServiceWelcomeString):
		if bytes.Equal(path, pathStationServiceWelcome) {
			return stationServiceWelcomeResponse
		}
	case len(pathStationServiceStationsString):
		if bytes.Equal(path, pathStationServiceStations) {
			return stationServiceStationsResponse
		}
	case len(pathTrainServiceTrainsWelcomeString):
		if path[8] == 't' {
			if bytes.Equal(path, pathTrainServiceTrainsWelcome) {
				return trainServiceTrainsWelcomeResponse
			}
		} else if bytes.Equal(path, pathPriceServicePricesWelcome) {
			return priceServicePricesWelcomeResponse
		}
	}
	return nil
}

func seedResponses() {
	stations := []station{
		{ID: "shanghai", Name: "Shanghai"},
		{ID: "suzhou", Name: "Suzhou"},
		{ID: "nanjing", Name: "Nanjing"},
		{ID: "beijing", Name: "Beijing"},
	}
	trains := []train{
		{ID: "GaoTieOne", Name: "GaoTieOne", ConfortClass: 120, EconomyClass: 600, AverageSpeed: 250},
		{ID: "DongCheOne", Name: "DongCheOne", ConfortClass: 100, EconomyClass: 500, AverageSpeed: 200},
	}
	routes := []route{
		{
			ID:             "route-sh-bj",
			Stations:       []string{"shanghai", "suzhou", "nanjing", "beijing"},
			Distances:      []int{0, 84, 301, 1318},
			StartStationID: "shanghai",
			EndStationID:   "beijing",
		},
		{
			ID:             "route-bj-sh",
			Stations:       []string{"beijing", "nanjing", "suzhou", "shanghai"},
			Distances:      []int{0, 1017, 1234, 1318},
			StartStationID: "beijing",
			EndStationID:   "shanghai",
		},
	}
	trips := []trip{
		{
			TripID:            "G1234",
			TrainTypeID:       "GaoTieOne",
			RouteID:           "route-sh-bj",
			StartingStationID: "shanghai",
			TerminalStationID: "beijing",
			StartTime:         "2026-07-20T08:00:00Z",
			EndTime:           "2026-07-20T13:10:00Z",
		},
		{
			TripID:            "D5678",
			TrainTypeID:       "DongCheOne",
			RouteID:           "route-bj-sh",
			StartingStationID: "beijing",
			TerminalStationID: "shanghai",
			StartTime:         "2026-07-20T09:30:00Z",
			EndTime:           "2026-07-20T16:05:00Z",
		},
	}
	prices := []price{
		{ID: "price-g-route-sh-bj", TrainType: "GaoTieOne", RouteID: "route-sh-bj", BasicPriceRate: 0.45, FirstClassRate: 0.80},
		{ID: "price-d-route-bj-sh", TrainType: "DongCheOne", RouteID: "route-bj-sh", BasicPriceRate: 0.32, FirstClassRate: 0.65},
	}
	configs := []config{
		{Name: "direct_ticket_allocation", Value: "true"},
		{Name: "seat_inventory_cache", Value: "readonly"},
	}

	configServiceWelcomeResponse = okResponse(text("Welcome to [ Config Service ]"))
	stationServiceWelcomeResponse = okResponse(text("Welcome to [ Station Service ]"))
	trainServiceTrainsWelcomeResponse = okResponse(text("Welcome to [ Train Service ]"))
	travelServiceWelcomeResponse = okResponse(text("Welcome to [ Travel Service ]"))
	routeServiceWelcomeResponse = okResponse(text("Welcome to [ Route Service ]"))
	priceServicePricesWelcomeResponse = okResponse(text("Welcome to [ Price Service ]"))
	stationServiceStationsResponse = okResponse(jsonResponse(stations))
	trainServiceTrainsResponse = okResponse(jsonResponse(trains))
	travelServiceTripsResponse = okResponse(jsonResponse(trips))
	routeServiceRoutesResponse = okResponse(jsonResponse(routes))
	priceServicePricesResponse = okResponse(jsonResponse(prices))
	configServiceConfigsResponse = okResponse(jsonResponse(configs))
}

func text(s string) response {
	return response{contentType: "text/plain; charset=utf-8", body: []byte(s)}
}

func jsonResponse(data interface{}) response {
	body, err := json.Marshal(envelope{Status: 1, Msg: "Success", Data: data})
	if err != nil {
		panic(err)
	}
	return response{contentType: "application/json; charset=utf-8", body: body}
}

var (
	headerTerminator = []byte("\r\n\r\n")
	schemeHTTP       = []byte("http://")
	schemeHTTPS      = []byte("https://")

	pathConfigServiceWelcome      = []byte(pathConfigServiceWelcomeString)
	pathStationServiceWelcome     = []byte(pathStationServiceWelcomeString)
	pathTrainServiceTrainsWelcome = []byte(pathTrainServiceTrainsWelcomeString)
	pathTravelServiceWelcome      = []byte(pathTravelServiceWelcomeString)
	pathRouteServiceWelcome       = []byte(pathRouteServiceWelcomeString)
	pathPriceServicePricesWelcome = []byte(pathPriceServicePricesWelcomeString)
	pathStationServiceStations    = []byte(pathStationServiceStationsString)
	pathTrainServiceTrains        = []byte(pathTrainServiceTrainsString)
	pathTravelServiceTrips        = []byte(pathTravelServiceTripsString)
	pathRouteServiceRoutes        = []byte(pathRouteServiceRoutesString)
	pathPriceServicePrices        = []byte(pathPriceServicePricesString)
	pathConfigServiceConfigs      = []byte(pathConfigServiceConfigsString)

	configServiceWelcomeResponse      []byte
	stationServiceWelcomeResponse     []byte
	trainServiceTrainsWelcomeResponse []byte
	travelServiceWelcomeResponse      []byte
	routeServiceWelcomeResponse       []byte
	priceServicePricesWelcomeResponse []byte
	stationServiceStationsResponse    []byte
	trainServiceTrainsResponse        []byte
	travelServiceTripsResponse        []byte
	routeServiceRoutesResponse        []byte
	priceServicePricesResponse        []byte
	configServiceConfigsResponse      []byte

	notFoundResponse         = fullResponse("404 Not Found", "text/plain; charset=utf-8", []byte("404 page not found\n"), "")
	methodNotAllowedResponse = fullResponse("405 Method Not Allowed", "text/plain; charset=utf-8", []byte("method not allowed\n"), "Allow: GET\r\n")
)

const (
	pathConfigServiceWelcomeString      = "/api/v1/configservice/welcome"
	pathStationServiceWelcomeString     = "/api/v1/stationservice/welcome"
	pathTrainServiceTrainsWelcomeString = "/api/v1/trainservice/trains/welcome"
	pathTravelServiceWelcomeString      = "/api/v1/travelservice/welcome"
	pathRouteServiceWelcomeString       = "/api/v1/routeservice/welcome"
	pathPriceServicePricesWelcomeString = "/api/v1/priceservice/prices/welcome"
	pathStationServiceStationsString    = "/api/v1/stationservice/stations"
	pathTrainServiceTrainsString        = "/api/v1/trainservice/trains"
	pathTravelServiceTripsString        = "/api/v1/travelservice/trips"
	pathRouteServiceRoutesString        = "/api/v1/routeservice/routes"
	pathPriceServicePricesString        = "/api/v1/priceservice/prices"
	pathConfigServiceConfigsString      = "/api/v1/configservice/configs"
)

func okResponse(resp response) []byte {
	return fullResponse("200 OK", resp.contentType, resp.body, "")
}

func fullResponse(status string, contentType string, body []byte, extraHeaders string) []byte {
	header := "HTTP/1.1 " + status + "\r\n" +
		"Content-Type: " + contentType + "\r\n" +
		"Cache-Control: public, max-age=3600, immutable\r\n" +
		"Content-Length: " + stringInt(len(body)) + "\r\n" +
		extraHeaders +
		"Connection: close\r\n\r\n"
	resp := make([]byte, 0, len(header)+len(body))
	resp = append(resp, header...)
	resp = append(resp, body...)
	return resp
}

func stringInt(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}
