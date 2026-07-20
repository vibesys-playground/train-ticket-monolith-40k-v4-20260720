package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
)

const listenAddr = "127.0.0.1:18080"

const (
	methodGet    = "GET"
	methodPost   = "POST"
	methodPut    = "PUT"
	methodDelete = "DELETE"

	statusOK                  = 200
	statusCreated             = 201
	statusBadRequest          = 400
	statusNotFound            = 404
	statusMethodNotAllowed    = 405
	statusInternalServerError = 500

	contentTypeJSON = "application/json; charset=utf-8"
	contentTypeText = "text/plain; charset=utf-8"
)

type envelope struct {
	Status int         `json:"status"`
	Msg    string      `json:"msg"`
	Data   interface{} `json:"data"`
}

type configEntity struct {
	Name        string `json:"name"`
	Value       string `json:"value"`
	Description string `json:"description"`
}

type stationEntity struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	StayTime int    `json:"stayTime"`
}

type trainEntity struct {
	ID           string `json:"id"`
	EconomyClass int    `json:"economyClass"`
	ConfortClass int    `json:"confortClass"`
	AverageSpeed int    `json:"averageSpeed"`
}

type routeEntity struct {
	ID                string   `json:"id"`
	Stations          []string `json:"stations"`
	Distances         []int    `json:"distances"`
	StartStationID    string   `json:"startStationId"`
	TerminalStationID string   `json:"terminalStationId"`
}

type priceEntity struct {
	ID                  string  `json:"id"`
	TrainType           string  `json:"trainType"`
	RouteID             string  `json:"routeId"`
	BasicPriceRate      float64 `json:"basicPriceRate"`
	FirstClassPriceRate float64 `json:"firstClassPriceRate"`
}

type tripID struct {
	Type   string `json:"type"`
	Number string `json:"number"`
}

type tripEntity struct {
	TripID            tripID `json:"tripId"`
	TrainTypeID       string `json:"trainTypeId"`
	RouteID           string `json:"routeId"`
	StartingTime      int64  `json:"startingTime"`
	StartingStationID string `json:"startingStationId"`
	StationsID        string `json:"stationsId"`
	TerminalStationID string `json:"terminalStationId"`
	EndTime           int64  `json:"endTime"`
}

type routeWrite struct {
	ID                string   `json:"id"`
	StartStation      string   `json:"startStation"`
	EndStation        string   `json:"endStation"`
	StationList       string   `json:"stationList"`
	DistanceList      string   `json:"distanceList"`
	Stations          []string `json:"stations"`
	Distances         []int    `json:"distances"`
	StartStationID    string   `json:"startStationId"`
	TerminalStationID string   `json:"terminalStationId"`
}

type tripWrite struct {
	TripID            json.RawMessage `json:"tripId"`
	TrainTypeID       string          `json:"trainTypeId"`
	RouteID           string          `json:"routeId"`
	StartingTime      int64           `json:"startingTime"`
	StartingStationID string          `json:"startingStationId"`
	StationsID        string          `json:"stationsId"`
	TerminalStationID string          `json:"terminalStationId"`
	EndTime           int64           `json:"endTime"`
}

type seedCatalog struct {
	Configs  []configEntity  `json:"config"`
	Stations []stationEntity `json:"station"`
	Trains   []trainEntity   `json:"train"`
	Trips    []tripEntity    `json:"travel"`
	Routes   []routeEntity   `json:"route"`
	Prices   []priceEntity   `json:"price"`
}

type persistRecord struct {
	Op      string          `json:"op"`
	Service string          `json:"service"`
	Key     string          `json:"key,omitempty"`
	Data    json.RawMessage `json:"data,omitempty"`
}

type cachedList struct {
	version uint64
	body    []byte
}

type listCache struct {
	version   atomic.Uint64
	value     atomic.Value
	rebuildMu sync.Mutex
}

type commitRequest struct {
	event []byte
	apply func()
	done  chan error
}

type miniRequest struct {
	method string
	path   string
	body   []byte
	close  bool
}

type miniResponse struct {
	status      int
	contentType string
	allow       string
	body        []byte
}

type store struct {
	mu       sync.RWMutex
	commitMu sync.Mutex

	configs           map[string]configEntity
	configBodies      map[string][]byte
	configRawBodies   map[string][]byte
	configOrder       []string
	stations          map[string]stationEntity
	stationBodies     map[string][]byte
	stationRawBodies  map[string][]byte
	stationOrder      []string
	stationByName     map[string]string
	stationNameBodies map[string][]byte
	stationIDBodies   map[string][]byte
	trains            map[string]trainEntity
	trainBodies       map[string][]byte
	trainRawBodies    map[string][]byte
	trainOrder        []string
	routes            map[string]routeEntity
	routeBodies       map[string][]byte
	routeRawBodies    map[string][]byte
	routeOrder        []string
	routeByPair       map[string][]string
	routePairBodies   map[string][]byte
	prices            map[string]priceEntity
	priceBodies       map[string][]byte
	priceRawBodies    map[string][]byte
	priceOrder        []string
	priceByRouteTrain map[string]string
	priceLookupBodies map[string][]byte
	trips             map[string]tripEntity
	tripBodies        map[string][]byte
	tripRawBodies     map[string][]byte
	tripOrder         []string

	configList  listCache
	stationList listCache
	trainList   listCache
	routeList   listCache
	priceList   listCache
	tripList    listCache

	logFile  *os.File
	commitCh chan *commitRequest
}

func main() {
	dataDir := os.Getenv("TRAIN_TICKET_DATA_DIR")
	if dataDir == "" {
		dataDir = ".train-ticket-data"
	}
	st, err := openStore(dataDir)
	if err != nil {
		log.Fatalf("initialize store: %v", err)
	}
	defer st.close()

	ln, err := net.Listen("tcp", listenAddr)
	if err != nil {
		log.Fatalf("serve: %v", err)
	}
	defer ln.Close()
	for {
		conn, err := ln.Accept()
		if err != nil {
			log.Printf("accept: %v", err)
			continue
		}
		if tcp, ok := conn.(*net.TCPConn); ok {
			_ = tcp.SetNoDelay(true)
		}
		go st.serveConn(conn)
	}
}

func openStore(dataDir string) (*store, error) {
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return nil, err
	}
	st := newSeededStore()
	logPath := filepath.Join(dataDir, "events.jsonl")
	if err := st.replay(logPath); err != nil {
		return nil, err
	}
	file, err := os.OpenFile(logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, err
	}
	st.logFile = file
	st.startCommitWriter()
	return st, nil
}

func newSeededStore() *store {
	st := &store{
		configs:           map[string]configEntity{},
		configBodies:      map[string][]byte{},
		configRawBodies:   map[string][]byte{},
		stations:          map[string]stationEntity{},
		stationBodies:     map[string][]byte{},
		stationRawBodies:  map[string][]byte{},
		stationByName:     map[string]string{},
		stationNameBodies: map[string][]byte{},
		stationIDBodies:   map[string][]byte{},
		trains:            map[string]trainEntity{},
		trainBodies:       map[string][]byte{},
		trainRawBodies:    map[string][]byte{},
		routes:            map[string]routeEntity{},
		routeBodies:       map[string][]byte{},
		routeRawBodies:    map[string][]byte{},
		routeByPair:       map[string][]string{},
		routePairBodies:   map[string][]byte{},
		prices:            map[string]priceEntity{},
		priceBodies:       map[string][]byte{},
		priceRawBodies:    map[string][]byte{},
		priceByRouteTrain: map[string]string{},
		priceLookupBodies: map[string][]byte{},
		trips:             map[string]tripEntity{},
		tripBodies:        map[string][]byte{},
		tripRawBodies:     map[string][]byte{},
	}
	var seed seedCatalog
	if err := json.Unmarshal([]byte(seedCatalogJSON), &seed); err != nil {
		panic(err)
	}
	for _, item := range seed.Configs {
		st.upsertConfig(item, nil)
	}
	for _, item := range seed.Stations {
		st.upsertStation(item, nil)
	}
	for _, item := range seed.Trains {
		st.upsertTrain(item, nil)
	}
	for _, item := range seed.Routes {
		st.upsertRoute(item, nil)
	}
	for _, item := range seed.Prices {
		st.upsertPrice(item, nil)
	}
	for _, item := range seed.Trips {
		st.upsertTrip(item, nil)
	}
	return st
}

func (st *store) replay(path string) error {
	file, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer file.Close()
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 0, 64*1024), 8*1024*1024)
	for scanner.Scan() {
		line := scanner.Bytes()
		if len(strings.TrimSpace(string(line))) == 0 {
			continue
		}
		var event persistRecord
		if err := json.Unmarshal(line, &event); err != nil {
			continue
		}
		st.applyEvent(event)
	}
	return scanner.Err()
}

func (st *store) close() {
	if st.logFile != nil {
		_ = st.logFile.Close()
	}
}

func (st *store) serveConn(conn net.Conn) {
	defer conn.Close()
	reader := bufio.NewReaderSize(conn, 4096)
	writer := bufio.NewWriterSize(conn, 4096)
	for {
		req, err := readMiniRequest(reader)
		if err != nil {
			if !errors.Is(err, io.EOF) {
				_ = writeMiniResponse(writer, miniResponse{
					status:      statusBadRequest,
					contentType: contentTypeJSON,
					body:        encodeEnvelopeJSON(0, err.Error(), nil),
				}, true)
			}
			return
		}
		if err := writeMiniResponse(writer, st.dispatch(req), req.close); err != nil {
			return
		}
		if req.close {
			return
		}
	}
}

func readMiniRequest(reader *bufio.Reader) (miniRequest, error) {
	line, err := reader.ReadString('\n')
	if err != nil {
		return miniRequest{}, err
	}
	line = strings.TrimRight(line, "\r\n")
	parts := strings.SplitN(line, " ", 3)
	if len(parts) != 3 {
		return miniRequest{}, errors.New("bad request line")
	}
	target := parts[1]
	if query := strings.IndexByte(target, '?'); query >= 0 {
		target = target[:query]
	}
	path, err := url.PathUnescape(target)
	if err != nil {
		path = target
	}
	req := miniRequest{
		method: parts[0],
		path:   cleanPath(path),
	}
	contentLength := 0
	for {
		headerLine, err := reader.ReadString('\n')
		if err != nil {
			return miniRequest{}, err
		}
		headerLine = strings.TrimRight(headerLine, "\r\n")
		if headerLine == "" {
			break
		}
		colon := strings.IndexByte(headerLine, ':')
		if colon <= 0 {
			continue
		}
		name := headerLine[:colon]
		value := strings.TrimSpace(headerLine[colon+1:])
		switch {
		case strings.EqualFold(name, "Content-Length"):
			n, err := strconv.Atoi(value)
			if err != nil || n < 0 {
				return miniRequest{}, errors.New("invalid Content-Length")
			}
			contentLength = n
		case strings.EqualFold(name, "Connection"):
			if headerHasToken(value, "close") {
				req.close = true
			}
		}
	}
	if contentLength > 0 {
		req.body = make([]byte, contentLength)
		if _, err := io.ReadFull(reader, req.body); err != nil {
			return miniRequest{}, err
		}
	}
	return req, nil
}

func headerHasToken(value, token string) bool {
	for _, part := range strings.Split(value, ",") {
		if strings.EqualFold(strings.TrimSpace(part), token) {
			return true
		}
	}
	return false
}

func (st *store) dispatch(req miniRequest) miniResponse {
	path := req.path
	switch {
	case strings.HasPrefix(path, "/api/v1/configservice"):
		return st.handleConfig(req, strings.TrimPrefix(path, "/api/v1/configservice"))
	case strings.HasPrefix(path, "/api/v1/stationservice"):
		return st.handleStation(req, strings.TrimPrefix(path, "/api/v1/stationservice"))
	case strings.HasPrefix(path, "/api/v1/trainservice"):
		return st.handleTrain(req, strings.TrimPrefix(path, "/api/v1/trainservice"))
	case strings.HasPrefix(path, "/api/v1/routeservice"):
		return st.handleRoute(req, strings.TrimPrefix(path, "/api/v1/routeservice"))
	case strings.HasPrefix(path, "/api/v1/priceservice"):
		return st.handlePrice(req, strings.TrimPrefix(path, "/api/v1/priceservice"))
	case strings.HasPrefix(path, "/api/v1/travelservice"):
		return st.handleTravel(req, strings.TrimPrefix(path, "/api/v1/travelservice"))
	default:
		return notFoundResponse()
	}
}

func cleanPath(path string) string {
	if path == "" {
		return "/"
	}
	if len(path) > 1 && strings.HasSuffix(path, "/") {
		return strings.TrimRight(path, "/")
	}
	return path
}

func (st *store) handleConfig(req miniRequest, path string) miniResponse {
	if req.method == methodGet && path == "/welcome" {
		return textResponse("Welcome to [ Config Service ] !")
	}
	if path == "/configs" {
		switch req.method {
		case methodGet:
			return cachedJSONResponse(statusOK, st.configListBody())
		case methodPost:
			var item configEntity
			if err := decodeBody(req.body, &item); err != nil {
				return badRequestResponse(err)
			}
			body := encodeSuccessJSON(item)
			if err := st.mutate("config", item.Name, item, func() { st.upsertConfig(item, body) }); err != nil {
				return errorResponse(err)
			}
			return cachedJSONResponse(statusCreated, body)
		case methodPut:
			var item configEntity
			if err := decodeBody(req.body, &item); err != nil {
				return badRequestResponse(err)
			}
			body := encodeSuccessJSON(item)
			if err := st.mutate("config", item.Name, item, func() { st.upsertConfig(item, body) }); err != nil {
				return errorResponse(err)
			}
			return cachedJSONResponse(statusOK, body)
		default:
			return methodNotAllowedResponse("GET, POST, PUT")
		}
	}
	if strings.HasPrefix(path, "/configs/") {
		name := strings.TrimPrefix(path, "/configs/")
		switch req.method {
		case methodGet:
			st.mu.RLock()
			body, ok := st.configBodies[name]
			st.mu.RUnlock()
			if !ok {
				return jsonResponse(statusOK, 0, "Not Found", nil)
			}
			return cachedJSONResponse(statusOK, body)
		case methodDelete:
			if err := st.mutateDelete("config", name, func() { st.deleteConfig(name) }); err != nil {
				return errorResponse(err)
			}
			return jsonResponse(statusOK, 1, "Success", nil)
		default:
			return methodNotAllowedResponse("GET, DELETE")
		}
	}
	return notFoundResponse()
}

func (st *store) handleStation(req miniRequest, path string) miniResponse {
	if req.method == methodGet && path == "/welcome" {
		return textResponse("Welcome to [ Station Service ] !")
	}
	if path == "/stations" {
		switch req.method {
		case methodGet:
			return cachedJSONResponse(statusOK, st.stationListBody())
		case methodPost:
			var item stationEntity
			if err := decodeBody(req.body, &item); err != nil {
				return badRequestResponse(err)
			}
			body := encodeSuccessJSON(item)
			if err := st.mutate("station", item.ID, item, func() { st.upsertStation(item, body) }); err != nil {
				return errorResponse(err)
			}
			return cachedJSONResponse(statusCreated, body)
		case methodPut:
			var item stationEntity
			if err := decodeBody(req.body, &item); err != nil {
				return badRequestResponse(err)
			}
			body := encodeSuccessJSON(item)
			if err := st.mutate("station", item.ID, item, func() { st.upsertStation(item, body) }); err != nil {
				return errorResponse(err)
			}
			return cachedJSONResponse(statusOK, body)
		case methodDelete:
			var item stationEntity
			if err := decodeBody(req.body, &item); err != nil {
				return badRequestResponse(err)
			}
			if err := st.mutateDelete("station", item.ID, func() { st.deleteStation(item.ID) }); err != nil {
				return errorResponse(err)
			}
			return jsonResponse(statusOK, 1, "Success", nil)
		default:
			return methodNotAllowedResponse("GET, POST, PUT, DELETE")
		}
	}
	if req.method == methodGet && strings.HasPrefix(path, "/stations/name/") {
		id := strings.TrimPrefix(path, "/stations/name/")
		st.mu.RLock()
		body, ok := st.stationNameBodies[id]
		st.mu.RUnlock()
		if !ok {
			return jsonResponse(statusOK, 0, "Not Found", nil)
		}
		return cachedJSONResponse(statusOK, body)
	}
	if req.method == methodGet && strings.HasPrefix(path, "/stations/id/") {
		name := strings.TrimPrefix(path, "/stations/id/")
		st.mu.RLock()
		body, ok := st.stationIDBodies[name]
		st.mu.RUnlock()
		if !ok {
			return jsonResponse(statusOK, 0, "Not Found", nil)
		}
		return cachedJSONResponse(statusOK, body)
	}
	return notFoundResponse()
}

func (st *store) handleTrain(req miniRequest, path string) miniResponse {
	if req.method == methodGet && path == "/trains/welcome" {
		return textResponse("Welcome to [ Train Service ] !")
	}
	if path == "/trains" {
		switch req.method {
		case methodGet:
			return cachedJSONResponse(statusOK, st.trainListBody())
		case methodPost, methodPut:
			var item trainEntity
			if err := decodeBody(req.body, &item); err != nil {
				return badRequestResponse(err)
			}
			body := encodeSuccessJSON(item)
			if err := st.mutate("train", item.ID, item, func() { st.upsertTrain(item, body) }); err != nil {
				return errorResponse(err)
			}
			return cachedJSONResponse(statusOK, body)
		default:
			return methodNotAllowedResponse("GET, POST, PUT")
		}
	}
	if strings.HasPrefix(path, "/trains/") {
		id := strings.TrimPrefix(path, "/trains/")
		switch req.method {
		case methodGet:
			st.mu.RLock()
			body, ok := st.trainBodies[id]
			st.mu.RUnlock()
			if !ok {
				return jsonResponse(statusOK, 0, "Not Found", nil)
			}
			return cachedJSONResponse(statusOK, body)
		case methodDelete:
			if err := st.mutateDelete("train", id, func() { st.deleteTrain(id) }); err != nil {
				return errorResponse(err)
			}
			return jsonResponse(statusOK, 1, "Success", nil)
		default:
			return methodNotAllowedResponse("GET, DELETE")
		}
	}
	return notFoundResponse()
}

func (st *store) handleRoute(req miniRequest, path string) miniResponse {
	if req.method == methodGet && path == "/welcome" {
		return textResponse("Welcome to [ Route Service ] !")
	}
	if path == "/routes" {
		switch req.method {
		case methodGet:
			return cachedJSONResponse(statusOK, st.routeListBody())
		case methodPost:
			var input routeWrite
			if err := decodeBody(req.body, &input); err != nil {
				return badRequestResponse(err)
			}
			item, err := normalizeRoute(input)
			if err != nil {
				return badRequestResponse(err)
			}
			body := encodeSuccessJSON(item)
			if err := st.mutate("route", item.ID, item, func() { st.upsertRoute(item, body) }); err != nil {
				return errorResponse(err)
			}
			return cachedJSONResponse(statusOK, body)
		default:
			return methodNotAllowedResponse("GET, POST")
		}
	}
	if strings.HasPrefix(path, "/routes/") {
		parts := strings.Split(strings.TrimPrefix(path, "/routes/"), "/")
		switch {
		case req.method == methodGet && len(parts) == 1:
			st.mu.RLock()
			body, ok := st.routeBodies[parts[0]]
			st.mu.RUnlock()
			if !ok {
				return jsonResponse(statusOK, 0, "Not Found", nil)
			}
			return cachedJSONResponse(statusOK, body)
		case req.method == methodDelete && len(parts) == 1:
			id := parts[0]
			if err := st.mutateDelete("route", id, func() { st.deleteRoute(id) }); err != nil {
				return errorResponse(err)
			}
			return jsonResponse(statusOK, 1, "Success", nil)
		case req.method == methodGet && len(parts) == 2:
			start, terminal := parts[0], parts[1]
			st.mu.RLock()
			body, ok := st.routePairBodies[routePairKey(start, terminal)]
			st.mu.RUnlock()
			if !ok {
				body = emptyRouteLookupBody
			}
			return cachedJSONResponse(statusOK, body)
		default:
			return methodNotAllowedResponse("GET, DELETE")
		}
	}
	return notFoundResponse()
}

func (st *store) handlePrice(req miniRequest, path string) miniResponse {
	if req.method == methodGet && path == "/prices/welcome" {
		return textResponse("Welcome to [ Price Service ] !")
	}
	if path == "/prices" {
		switch req.method {
		case methodGet:
			return cachedJSONResponse(statusOK, st.priceListBody())
		case methodPost:
			var item priceEntity
			if err := decodeBody(req.body, &item); err != nil {
				return badRequestResponse(err)
			}
			body := encodeSuccessJSON(item)
			if err := st.mutate("price", item.ID, item, func() { st.upsertPrice(item, body) }); err != nil {
				return errorResponse(err)
			}
			return cachedJSONResponse(statusCreated, body)
		case methodPut:
			var item priceEntity
			if err := decodeBody(req.body, &item); err != nil {
				return badRequestResponse(err)
			}
			body := encodeSuccessJSON(item)
			if err := st.mutate("price", item.ID, item, func() { st.upsertPrice(item, body) }); err != nil {
				return errorResponse(err)
			}
			return cachedJSONResponse(statusOK, body)
		case methodDelete:
			var item priceEntity
			if err := decodeBody(req.body, &item); err != nil {
				return badRequestResponse(err)
			}
			key := item.ID
			if key == "" {
				key = priceIndexKey(item.RouteID, item.TrainType)
			}
			if err := st.mutateDelete("price", key, func() { st.deletePrice(item) }); err != nil {
				return errorResponse(err)
			}
			return jsonResponse(statusOK, 1, "Success", nil)
		default:
			return methodNotAllowedResponse("GET, POST, PUT, DELETE")
		}
	}
	if req.method == methodGet && strings.HasPrefix(path, "/prices/") {
		parts := strings.Split(strings.TrimPrefix(path, "/prices/"), "/")
		if len(parts) != 2 {
			return notFoundResponse()
		}
		st.mu.RLock()
		body, ok := st.priceLookupBodies[priceIndexKey(parts[0], parts[1])]
		st.mu.RUnlock()
		if !ok {
			return jsonResponse(statusOK, 0, "Not Found", nil)
		}
		return cachedJSONResponse(statusOK, body)
	}
	return notFoundResponse()
}

func (st *store) handleTravel(req miniRequest, path string) miniResponse {
	if req.method == methodGet && path == "/welcome" {
		return textResponse("Welcome to [ Travel Service ] !")
	}
	if path == "/trips" {
		switch req.method {
		case methodGet:
			return cachedJSONResponse(statusOK, st.tripListBody())
		case methodPost:
			item, err := decodeTrip(req.body)
			if err != nil {
				return badRequestResponse(err)
			}
			body := encodeSuccessJSON(item)
			if err := st.mutate("travel", tripKey(item.TripID), item, func() { st.upsertTrip(item, body) }); err != nil {
				return errorResponse(err)
			}
			return cachedJSONResponse(statusCreated, body)
		case methodPut:
			item, err := decodeTrip(req.body)
			if err != nil {
				return badRequestResponse(err)
			}
			body := encodeSuccessJSON(item)
			if err := st.mutate("travel", tripKey(item.TripID), item, func() { st.upsertTrip(item, body) }); err != nil {
				return errorResponse(err)
			}
			return cachedJSONResponse(statusOK, body)
		default:
			return methodNotAllowedResponse("GET, POST, PUT")
		}
	}
	if strings.HasPrefix(path, "/trips/") {
		key := strings.TrimPrefix(path, "/trips/")
		switch req.method {
		case methodGet:
			st.mu.RLock()
			body, ok := st.tripBodies[key]
			st.mu.RUnlock()
			if !ok {
				return jsonResponse(statusOK, 0, "Not Found", nil)
			}
			return cachedJSONResponse(statusOK, body)
		case methodDelete:
			if err := st.mutateDelete("travel", key, func() { st.deleteTrip(key) }); err != nil {
				return errorResponse(err)
			}
			return jsonResponse(statusOK, 1, "Success", nil)
		default:
			return methodNotAllowedResponse("GET, DELETE")
		}
	}
	return notFoundResponse()
}

func decodeBody(body []byte, target interface{}) error {
	return json.Unmarshal(body, target)
}

func decodeTrip(body []byte) (tripEntity, error) {
	var input tripWrite
	if err := decodeBody(body, &input); err != nil {
		return tripEntity{}, err
	}
	id, err := parseTripID(input.TripID)
	if err != nil {
		return tripEntity{}, err
	}
	return tripEntity{
		TripID:            id,
		TrainTypeID:       input.TrainTypeID,
		RouteID:           input.RouteID,
		StartingTime:      input.StartingTime,
		StartingStationID: input.StartingStationID,
		StationsID:        input.StationsID,
		TerminalStationID: input.TerminalStationID,
		EndTime:           input.EndTime,
	}, nil
}

func parseTripID(raw json.RawMessage) (tripID, error) {
	var compact string
	if err := json.Unmarshal(raw, &compact); err == nil {
		if len(compact) < 2 {
			return tripID{}, fmt.Errorf("invalid tripId %q", compact)
		}
		return tripID{Type: compact[:1], Number: compact[1:]}, nil
	}
	var id tripID
	if err := json.Unmarshal(raw, &id); err != nil {
		return tripID{}, err
	}
	if id.Type == "" || id.Number == "" {
		return tripID{}, errors.New("tripId requires type and number")
	}
	return id, nil
}

func normalizeRoute(input routeWrite) (routeEntity, error) {
	stations := input.Stations
	if input.StationList != "" {
		stations = splitCSV(input.StationList)
	}
	distances := input.Distances
	if input.DistanceList != "" {
		parsed, err := parseIntCSV(input.DistanceList)
		if err != nil {
			return routeEntity{}, err
		}
		distances = parsed
	}
	start := firstNonEmpty(input.StartStation, input.StartStationID)
	terminal := firstNonEmpty(input.EndStation, input.TerminalStationID)
	if start == "" && len(stations) > 0 {
		start = stations[0]
	}
	if terminal == "" && len(stations) > 0 {
		terminal = stations[len(stations)-1]
	}
	if input.ID == "" {
		return routeEntity{}, errors.New("route id is required")
	}
	if len(stations) != len(distances) {
		return routeEntity{}, errors.New("route station and distance counts differ")
	}
	return routeEntity{
		ID:                input.ID,
		Stations:          stations,
		Distances:         distances,
		StartStationID:    start,
		TerminalStationID: terminal,
	}, nil
}

func splitCSV(value string) []string {
	raw := strings.Split(value, ",")
	out := make([]string, 0, len(raw))
	for _, part := range raw {
		out = append(out, strings.TrimSpace(part))
	}
	return out
}

func parseIntCSV(value string) ([]int, error) {
	raw := strings.Split(value, ",")
	out := make([]int, 0, len(raw))
	for _, part := range raw {
		n, err := strconv.Atoi(strings.TrimSpace(part))
		if err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, nil
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}

func (st *store) mutate(service, key string, value interface{}, apply func()) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	event, err := json.Marshal(persistRecord{Op: "upsert", Service: service, Key: key, Data: data})
	if err != nil {
		return err
	}
	return st.persistThenApply(event, apply)
}

func (st *store) mutateDelete(service, key string, apply func()) error {
	event, err := json.Marshal(persistRecord{Op: "delete", Service: service, Key: key})
	if err != nil {
		return err
	}
	return st.persistThenApply(event, apply)
}

func (st *store) persistThenApply(event []byte, apply func()) error {
	if st.logFile == nil {
		st.commitMu.Lock()
		defer st.commitMu.Unlock()
		st.mu.Lock()
		defer st.mu.Unlock()
		apply()
		return nil
	}

	req := &commitRequest{
		event: event,
		apply: apply,
		done:  make(chan error, 1),
	}
	st.commitCh <- req
	return <-req.done
}

func (st *store) startCommitWriter() {
	st.commitCh = make(chan *commitRequest, 4096)
	go st.runCommitWriter()
}

func (st *store) runCommitWriter() {
	for first := range st.commitCh {
		batch := []*commitRequest{first}
	drain:
		for {
			select {
			case req := <-st.commitCh:
				batch = append(batch, req)
			default:
				break drain
			}
		}

		err := st.appendDurableBatch(batch)
		if err == nil {
			st.mu.Lock()
			for _, req := range batch {
				req.apply()
			}
			st.mu.Unlock()
		}
		for _, req := range batch {
			req.done <- err
		}
	}
}

func (st *store) appendDurableBatch(batch []*commitRequest) error {
	total := 0
	for _, req := range batch {
		total += len(req.event) + 1
	}
	buf := make([]byte, 0, total)
	for _, req := range batch {
		buf = append(buf, req.event...)
		buf = append(buf, '\n')
	}
	for len(buf) > 0 {
		n, err := st.logFile.Write(buf)
		if err != nil {
			return err
		}
		if n == 0 {
			return io.ErrShortWrite
		}
		buf = buf[n:]
	}
	return st.logFile.Sync()
}

func (st *store) applyEvent(event persistRecord) {
	switch event.Service {
	case "config":
		if event.Op == "delete" {
			st.deleteConfig(event.Key)
			return
		}
		var item configEntity
		if json.Unmarshal(event.Data, &item) == nil {
			st.upsertConfig(item, nil)
		}
	case "station":
		if event.Op == "delete" {
			st.deleteStation(event.Key)
			return
		}
		var item stationEntity
		if json.Unmarshal(event.Data, &item) == nil {
			st.upsertStation(item, nil)
		}
	case "train":
		if event.Op == "delete" {
			st.deleteTrain(event.Key)
			return
		}
		var item trainEntity
		if json.Unmarshal(event.Data, &item) == nil {
			st.upsertTrain(item, nil)
		}
	case "route":
		if event.Op == "delete" {
			st.deleteRoute(event.Key)
			return
		}
		var item routeEntity
		if json.Unmarshal(event.Data, &item) == nil {
			st.upsertRoute(item, nil)
		}
	case "price":
		if event.Op == "delete" {
			st.deletePriceByKey(event.Key)
			return
		}
		var item priceEntity
		if json.Unmarshal(event.Data, &item) == nil {
			st.upsertPrice(item, nil)
		}
	case "travel":
		if event.Op == "delete" {
			st.deleteTrip(event.Key)
			return
		}
		var item tripEntity
		if json.Unmarshal(event.Data, &item) == nil {
			st.upsertTrip(item, nil)
		}
	}
}

func (st *store) upsertConfig(item configEntity, body []byte) {
	if _, exists := st.configs[item.Name]; !exists {
		st.configOrder = append(st.configOrder, item.Name)
	}
	if body == nil {
		body = encodeSuccessJSON(item)
	}
	st.configs[item.Name] = item
	st.configBodies[item.Name] = body
	st.configRawBodies[item.Name] = encodeEntityJSON(item)
	st.configList.markDirty()
}

func (st *store) deleteConfig(name string) {
	delete(st.configs, name)
	delete(st.configBodies, name)
	delete(st.configRawBodies, name)
	st.configOrder = removeKey(st.configOrder, name)
	st.configList.markDirty()
}

func (st *store) upsertStation(item stationEntity, body []byte) {
	if old, exists := st.stations[item.ID]; exists {
		delete(st.stationByName, old.Name)
		delete(st.stationIDBodies, old.Name)
	} else {
		st.stationOrder = append(st.stationOrder, item.ID)
	}
	if body == nil {
		body = encodeSuccessJSON(item)
	}
	st.stations[item.ID] = item
	st.stationBodies[item.ID] = body
	st.stationRawBodies[item.ID] = encodeEntityJSON(item)
	st.stationByName[item.Name] = item.ID
	st.stationNameBodies[item.ID] = encodeSuccessJSON(item.Name)
	st.stationIDBodies[item.Name] = encodeSuccessJSON(item.ID)
	st.stationList.markDirty()
}

func (st *store) deleteStation(id string) {
	if old, ok := st.stations[id]; ok {
		delete(st.stationByName, old.Name)
		delete(st.stationIDBodies, old.Name)
	}
	delete(st.stations, id)
	delete(st.stationBodies, id)
	delete(st.stationRawBodies, id)
	delete(st.stationNameBodies, id)
	st.stationOrder = removeKey(st.stationOrder, id)
	st.stationList.markDirty()
}

func (st *store) upsertTrain(item trainEntity, body []byte) {
	if _, exists := st.trains[item.ID]; !exists {
		st.trainOrder = append(st.trainOrder, item.ID)
	}
	if body == nil {
		body = encodeSuccessJSON(item)
	}
	st.trains[item.ID] = item
	st.trainBodies[item.ID] = body
	st.trainRawBodies[item.ID] = encodeEntityJSON(item)
	st.trainList.markDirty()
}

func (st *store) deleteTrain(id string) {
	delete(st.trains, id)
	delete(st.trainBodies, id)
	delete(st.trainRawBodies, id)
	st.trainOrder = removeKey(st.trainOrder, id)
	st.trainList.markDirty()
}

func (st *store) upsertRoute(item routeEntity, body []byte) {
	old, exists := st.routes[item.ID]
	if !exists {
		st.routeOrder = append(st.routeOrder, item.ID)
	}
	if body == nil {
		body = encodeSuccessJSON(item)
	}
	st.routes[item.ID] = item
	st.routeBodies[item.ID] = body
	st.routeRawBodies[item.ID] = encodeEntityJSON(item)
	newPair := routePairKey(item.StartStationID, item.TerminalStationID)
	if exists {
		oldPair := routePairKey(old.StartStationID, old.TerminalStationID)
		if oldPair != newPair {
			st.rebuildRoutePair(oldPair)
		}
	}
	st.rebuildRoutePair(newPair)
	st.routeList.markDirty()
}

func (st *store) deleteRoute(id string) {
	old, ok := st.routes[id]
	delete(st.routes, id)
	delete(st.routeBodies, id)
	delete(st.routeRawBodies, id)
	st.routeOrder = removeKey(st.routeOrder, id)
	if ok {
		st.rebuildRoutePair(routePairKey(old.StartStationID, old.TerminalStationID))
	}
	st.routeList.markDirty()
}

func (st *store) upsertPrice(item priceEntity, body []byte) {
	if old, exists := st.prices[item.ID]; exists {
		delete(st.priceByRouteTrain, priceIndexKey(old.RouteID, old.TrainType))
		delete(st.priceLookupBodies, priceIndexKey(old.RouteID, old.TrainType))
	} else {
		st.priceOrder = append(st.priceOrder, item.ID)
	}
	if body == nil {
		body = encodeSuccessJSON(item)
	}
	st.prices[item.ID] = item
	st.priceBodies[item.ID] = body
	st.priceRawBodies[item.ID] = encodeEntityJSON(item)
	st.priceByRouteTrain[priceIndexKey(item.RouteID, item.TrainType)] = item.ID
	st.priceLookupBodies[priceIndexKey(item.RouteID, item.TrainType)] = body
	st.priceList.markDirty()
}

func (st *store) deletePrice(item priceEntity) {
	if item.ID != "" {
		st.deletePriceByKey(item.ID)
		return
	}
	if id, ok := st.priceByRouteTrain[priceIndexKey(item.RouteID, item.TrainType)]; ok {
		st.deletePriceByKey(id)
	}
}

func (st *store) deletePriceByKey(key string) {
	if old, ok := st.prices[key]; ok {
		delete(st.priceByRouteTrain, priceIndexKey(old.RouteID, old.TrainType))
		delete(st.priceLookupBodies, priceIndexKey(old.RouteID, old.TrainType))
		delete(st.prices, key)
		delete(st.priceBodies, key)
		delete(st.priceRawBodies, key)
		st.priceOrder = removeKey(st.priceOrder, key)
		st.priceList.markDirty()
		return
	}
	if id, ok := st.priceByRouteTrain[key]; ok {
		st.deletePriceByKey(id)
	}
}

func (st *store) upsertTrip(item tripEntity, body []byte) {
	key := tripKey(item.TripID)
	if _, exists := st.trips[key]; !exists {
		st.tripOrder = append(st.tripOrder, key)
	}
	if body == nil {
		body = encodeSuccessJSON(item)
	}
	st.trips[key] = item
	st.tripBodies[key] = body
	st.tripRawBodies[key] = encodeEntityJSON(item)
	st.tripList.markDirty()
}

func (st *store) deleteTrip(key string) {
	delete(st.trips, key)
	delete(st.tripBodies, key)
	delete(st.tripRawBodies, key)
	st.tripOrder = removeKey(st.tripOrder, key)
	st.tripList.markDirty()
}

func (c *listCache) markDirty() {
	c.version.Add(1)
}

func (c *listCache) loadClean() ([]byte, bool) {
	value := c.value.Load()
	if value == nil {
		return nil, false
	}
	cached := value.(cachedList)
	if cached.version != c.version.Load() {
		return nil, false
	}
	return cached.body, true
}

func (c *listCache) rebuild(build func() (uint64, []byte)) []byte {
	if body, ok := c.loadClean(); ok {
		return body
	}
	c.rebuildMu.Lock()
	defer c.rebuildMu.Unlock()
	if body, ok := c.loadClean(); ok {
		return body
	}
	version, body := build()
	c.value.Store(cachedList{version: version, body: body})
	return body
}

func (st *store) configListBody() []byte {
	return st.configList.rebuild(func() (uint64, []byte) {
		st.mu.RLock()
		defer st.mu.RUnlock()
		return st.configList.version.Load(), composeSuccessListJSON(st.configOrder, st.configRawBodies)
	})
}

func (st *store) stationListBody() []byte {
	return st.stationList.rebuild(func() (uint64, []byte) {
		st.mu.RLock()
		defer st.mu.RUnlock()
		return st.stationList.version.Load(), composeSuccessListJSON(st.stationOrder, st.stationRawBodies)
	})
}

func (st *store) trainListBody() []byte {
	return st.trainList.rebuild(func() (uint64, []byte) {
		st.mu.RLock()
		defer st.mu.RUnlock()
		return st.trainList.version.Load(), composeSuccessListJSON(st.trainOrder, st.trainRawBodies)
	})
}

func (st *store) routeListBody() []byte {
	return st.routeList.rebuild(func() (uint64, []byte) {
		st.mu.RLock()
		defer st.mu.RUnlock()
		return st.routeList.version.Load(), composeSuccessListJSON(st.routeOrder, st.routeRawBodies)
	})
}

func (st *store) priceListBody() []byte {
	return st.priceList.rebuild(func() (uint64, []byte) {
		st.mu.RLock()
		defer st.mu.RUnlock()
		return st.priceList.version.Load(), composeSuccessListJSON(st.priceOrder, st.priceRawBodies)
	})
}

func (st *store) tripListBody() []byte {
	return st.tripList.rebuild(func() (uint64, []byte) {
		st.mu.RLock()
		defer st.mu.RUnlock()
		return st.tripList.version.Load(), composeSuccessListJSON(st.tripOrder, st.tripRawBodies)
	})
}

func (st *store) rebuildRoutePair(pair string) {
	ids := make([]string, 0)
	for _, id := range st.routeOrder {
		item, ok := st.routes[id]
		if ok && routePairKey(item.StartStationID, item.TerminalStationID) == pair {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		delete(st.routeByPair, pair)
		delete(st.routePairBodies, pair)
		return
	}
	st.routeByPair[pair] = ids
	st.routePairBodies[pair] = composeSuccessListJSON(ids, st.routeRawBodies)
}

func tripKey(id tripID) string {
	return id.Type + id.Number
}

func routePairKey(start, terminal string) string {
	return start + "\x00" + terminal
}

func priceIndexKey(routeID, trainType string) string {
	return routeID + "\x00" + trainType
}

func removeKey(keys []string, key string) []string {
	for i, value := range keys {
		if value == key {
			copy(keys[i:], keys[i+1:])
			return keys[:len(keys)-1]
		}
	}
	return keys
}

func encodeSuccessJSON(data interface{}) []byte {
	return encodeEnvelopeJSON(1, "Success", data)
}

func encodeEntityJSON(data interface{}) []byte {
	body, err := json.Marshal(data)
	if err != nil {
		panic(err)
	}
	return body
}

func composeSuccessListJSON(order []string, rawBodies map[string][]byte) []byte {
	const prefix = `{"status":1,"msg":"Success","data":[`
	const suffix = "]}\n"

	count := 0
	total := len(prefix) + len(suffix)
	for _, key := range order {
		if raw, ok := rawBodies[key]; ok {
			total += len(raw)
			if count > 0 {
				total++
			}
			count++
		}
	}

	body := make([]byte, 0, total)
	body = append(body, prefix...)
	count = 0
	for _, key := range order {
		raw, ok := rawBodies[key]
		if !ok {
			continue
		}
		if count > 0 {
			body = append(body, ',')
		}
		body = append(body, raw...)
		count++
	}
	body = append(body, suffix...)
	return body
}

func encodeEnvelopeJSON(appStatus int, msg string, data interface{}) []byte {
	body, err := json.Marshal(envelope{Status: appStatus, Msg: msg, Data: data})
	if err != nil {
		panic(err)
	}
	return append(body, '\n')
}

var emptyRouteLookupBody = []byte("{\"status\":1,\"msg\":\"Success\",\"data\":[]}\n")

func textResponse(body string) miniResponse {
	return miniResponse{status: statusOK, contentType: contentTypeText, body: []byte(body)}
}

func jsonResponse(statusCode int, appStatus int, msg string, data interface{}) miniResponse {
	return miniResponse{
		status:      statusCode,
		contentType: contentTypeJSON,
		body:        encodeEnvelopeJSON(appStatus, msg, data),
	}
}

func cachedJSONResponse(statusCode int, body []byte) miniResponse {
	return miniResponse{status: statusCode, contentType: contentTypeJSON, body: body}
}

func badRequestResponse(err error) miniResponse {
	return jsonResponse(statusBadRequest, 0, err.Error(), nil)
}

func errorResponse(err error) miniResponse {
	return jsonResponse(statusInternalServerError, 0, err.Error(), nil)
}

func methodNotAllowedResponse(allow string) miniResponse {
	resp := jsonResponse(statusMethodNotAllowed, 0, "Method Not Allowed", nil)
	resp.allow = allow
	return resp
}

func notFoundResponse() miniResponse {
	return miniResponse{
		status:      statusNotFound,
		contentType: contentTypeText,
		body:        []byte("404 page not found\n"),
	}
}

func writeMiniResponse(writer *bufio.Writer, resp miniResponse, closeConn bool) error {
	if resp.contentType == "" {
		resp.contentType = contentTypeJSON
	}
	header := make([]byte, 0, 160+len(resp.contentType)+len(resp.allow))
	header = append(header, "HTTP/1.1 "...)
	header = strconv.AppendInt(header, int64(resp.status), 10)
	header = append(header, ' ')
	header = append(header, statusText(resp.status)...)
	header = append(header, "\r\nContent-Type: "...)
	header = append(header, resp.contentType...)
	header = append(header, "\r\nCache-Control: no-store\r\nContent-Length: "...)
	header = strconv.AppendInt(header, int64(len(resp.body)), 10)
	header = append(header, "\r\n"...)
	if resp.allow != "" {
		header = append(header, "Allow: "...)
		header = append(header, resp.allow...)
		header = append(header, "\r\n"...)
	}
	if closeConn {
		header = append(header, "Connection: close\r\n"...)
	}
	header = append(header, "\r\n"...)
	if _, err := writer.Write(header); err != nil {
		return err
	}
	if len(resp.body) > 0 {
		if _, err := writer.Write(resp.body); err != nil {
			return err
		}
	}
	return writer.Flush()
}

func statusText(status int) string {
	switch status {
	case statusOK:
		return "OK"
	case statusCreated:
		return "Created"
	case statusBadRequest:
		return "Bad Request"
	case statusNotFound:
		return "Not Found"
	case statusMethodNotAllowed:
		return "Method Not Allowed"
	case statusInternalServerError:
		return "Internal Server Error"
	default:
		return "Status"
	}
}

const seedCatalogJSON = `{
  "config": [
    {"name": "DirectTicketAllocationProportion", "value": "0.5", "description": "Allocation Proportion Of The Direct Ticket - From Start To End"}
  ],
  "station": [
    {"id": "beijing", "name": "Bei Jing", "stayTime": 10},
    {"id": "hangzhou", "name": "Hang Zhou", "stayTime": 9},
    {"id": "jiaxingnan", "name": "Jia Xing Nan", "stayTime": 2},
    {"id": "jinan", "name": "Ji Nan", "stayTime": 5},
    {"id": "nanjing", "name": "Nan Jing", "stayTime": 8},
    {"id": "shanghai", "name": "Shang Hai", "stayTime": 10},
    {"id": "shanghaihongqiao", "name": "Shang Hai Hong Qiao", "stayTime": 10},
    {"id": "shijiazhuang", "name": "Shi Jia Zhuang", "stayTime": 8},
    {"id": "suzhou", "name": "Su Zhou", "stayTime": 3},
    {"id": "taiyuan", "name": "Tai Yuan", "stayTime": 5},
    {"id": "wuxi", "name": "Wu Xi", "stayTime": 3},
    {"id": "xuzhou", "name": "Xu Zhou", "stayTime": 7},
    {"id": "zhenjiang", "name": "Zhen Jiang", "stayTime": 2}
  ],
  "train": [
    {"id": "TeKuai", "economyClass": 2147483647, "confortClass": 2147483647, "averageSpeed": 120},
    {"id": "ZhiDa", "economyClass": 2147483647, "confortClass": 2147483647, "averageSpeed": 120},
    {"id": "DongCheOne", "economyClass": 2147483647, "confortClass": 2147483647, "averageSpeed": 180},
    {"id": "GaoTieTwo", "economyClass": 2147483647, "confortClass": 2147483647, "averageSpeed": 200},
    {"id": "GaoTieOne", "economyClass": 2147483647, "confortClass": 2147483647, "averageSpeed": 250},
    {"id": "KuaiSu", "economyClass": 2147483647, "confortClass": 2147483647, "averageSpeed": 90}
  ],
  "travel": [
    {"tripId": {"type": "G", "number": "1234"}, "trainTypeId": "GaoTieOne", "routeId": "92708982-77af-4318-be25-57ccb0ff69ad", "startingTime": 1367629200000, "startingStationId": "shanghai", "stationsId": "suzhou", "terminalStationId": "taiyuan", "endTime": 1367653912000},
    {"tripId": {"type": "G", "number": "1237"}, "trainTypeId": "GaoTieTwo", "routeId": "084837bb-53c8-4438-87c8-0321a4d09917", "startingTime": 1367625600000, "startingStationId": "shanghai", "stationsId": "suzhou", "terminalStationId": "taiyuan", "endTime": 1367659312000},
    {"tripId": {"type": "G", "number": "1235"}, "trainTypeId": "GaoTieOne", "routeId": "aefcef3f-3f42-46e8-afd7-6cb2a928bd3d", "startingTime": 1367640000000, "startingStationId": "shanghai", "stationsId": "suzhou", "terminalStationId": "taiyuan", "endTime": 1367661112000},
    {"tripId": {"type": "D", "number": "1345"}, "trainTypeId": "DongCheOne", "routeId": "f3d4d4ef-693b-4456-8eed-59c0d717dd08", "startingTime": 1367622000000, "startingStationId": "shanghai", "stationsId": "suzhou", "terminalStationId": "taiyuan", "endTime": 1367668792000},
    {"tripId": {"type": "G", "number": "1236"}, "trainTypeId": "GaoTieOne", "routeId": "a3f256c1-0e43-4f7d-9c21-121bf258101f", "startingTime": 1367647200000, "startingStationId": "shanghai", "stationsId": "suzhou", "terminalStationId": "taiyuan", "endTime": 1367671912000}
  ],
  "route": [
    {"id": "92708982-77af-4318-be25-57ccb0ff69ad", "stations": ["nanjing", "zhenjiang", "wuxi", "suzhou", "shanghai"], "distances": [0, 100, 150, 200, 250], "startStationId": "nanjing", "terminalStationId": "shanghai"},
    {"id": "20eb7122-3a11-423f-b10a-be0dc5bce7db", "stations": ["shanghai", "taiyuan"], "distances": [0, 1300], "startStationId": "shanghai", "terminalStationId": "taiyuan"},
    {"id": "1367db1f-461e-4ab7-87ad-2bcc05fd9cb7", "stations": ["shanghaihongqiao", "jiaxingnan", "hangzhou"], "distances": [0, 150, 300], "startStationId": "shanghaihongqiao", "terminalStationId": "hangzhou"},
    {"id": "a3f256c1-0e43-4f7d-9c21-121bf258101f", "stations": ["nanjing", "suzhou", "shanghai"], "distances": [0, 200, 250], "startStationId": "nanjing", "terminalStationId": "shanghai"},
    {"id": "aefcef3f-3f42-46e8-afd7-6cb2a928bd3d", "stations": ["nanjing", "shanghai"], "distances": [0, 250], "startStationId": "nanjing", "terminalStationId": "shanghai"},
    {"id": "d693a2c5-ef87-4a3c-bef8-600b43f62c68", "stations": ["taiyuan", "shijiazhuang", "nanjing", "shanghai"], "distances": [0, 300, 950, 1300], "startStationId": "taiyuan", "terminalStationId": "shanghai"},
    {"id": "0b23bd3e-876a-4af3-b920-c50a90c90b04", "stations": ["shanghai", "nanjing", "shijiazhuang", "taiyuan"], "distances": [0, 350, 1000, 1300], "startStationId": "shanghai", "terminalStationId": "taiyuan"},
    {"id": "9fc9c261-3263-4bfa-82f8-bb44e06b2f52", "stations": ["nanjing", "xuzhou", "jinan", "beijing"], "distances": [0, 500, 700, 1200], "startStationId": "nanjing", "terminalStationId": "beijing"},
    {"id": "084837bb-53c8-4438-87c8-0321a4d09917", "stations": ["suzhou", "shanghai"], "distances": [0, 50], "startStationId": "suzhou", "terminalStationId": "shanghai"},
    {"id": "f3d4d4ef-693b-4456-8eed-59c0d717dd08", "stations": ["shanghai", "suzhou"], "distances": [0, 50], "startStationId": "shanghai", "terminalStationId": "suzhou"}
  ],
  "price": [
		{"id": "0eb474c9-f8be-4119-8681-eb538a404a6a", "trainType": "KuaiSu", "routeId": "1367db1f-461e-4ab7-87ad-2bcc05fd9cb7", "basicPriceRate": 0.2, "firstClassPriceRate": 1.0},
    {"id": "dd0e572e-7443-420c-8280-7d8215636069", "trainType": "TeKuai", "routeId": "20eb7122-3a11-423f-b10a-be0dc5bce7db", "basicPriceRate": 0.3, "firstClassPriceRate": 1.0},
    {"id": "8b059dc5-01a2-4f8f-8f94-6c886b38bb34", "trainType": "ZhiDa", "routeId": "d693a2c5-ef87-4a3c-bef8-600b43f62c68", "basicPriceRate": 0.32, "firstClassPriceRate": 1.0},
    {"id": "8fb01829-393f-4af4-9e96-f72866f94d14", "trainType": "ZhiDa", "routeId": "9fc9c261-3263-4bfa-82f8-bb44e06b2f52", "basicPriceRate": 0.35, "firstClassPriceRate": 1.0},
    {"id": "b90a6ad7-ffad-4624-9655-48e9e185fa6c", "trainType": "ZhiDa", "routeId": "0b23bd3e-876a-4af3-b920-c50a90c90b04", "basicPriceRate": 0.35, "firstClassPriceRate": 1.0},
    {"id": "6d20b8cb-039c-474c-ae25-b6177ea41152", "trainType": "GaoTieOne", "routeId": "92708982-77af-4318-be25-57ccb0ff69ad", "basicPriceRate": 0.38, "firstClassPriceRate": 1.0},
    {"id": "d5c4523a-827c-468c-95be-e9024a40572e", "trainType": "DongCheOne", "routeId": "f3d4d4ef-693b-4456-8eed-59c0d717dd08", "basicPriceRate": 0.45, "firstClassPriceRate": 1.0},
    {"id": "c5679b7e-4a54-4f52-9939-1ae86ba16fa7", "trainType": "GaoTieOne", "routeId": "aefcef3f-3f42-46e8-afd7-6cb2a928bd3d", "basicPriceRate": 0.5, "firstClassPriceRate": 1.0},
    {"id": "7de18cf8-bb17-4bb2-aeb4-85d8176d3a93", "trainType": "GaoTieTwo", "routeId": "084837bb-53c8-4438-87c8-0321a4d09917", "basicPriceRate": 0.6, "firstClassPriceRate": 1.0},
    {"id": "719287d6-d3e7-4b54-9a92-71d039748b22", "trainType": "GaoTieOne", "routeId": "a3f256c1-0e43-4f7d-9c21-121bf258101f", "basicPriceRate": 0.7, "firstClassPriceRate": 1.0}
  ]
}`
