package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const listenAddr = "127.0.0.1:18080"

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

type store struct {
	mu    sync.RWMutex
	logMu sync.Mutex

	configs           map[string]configEntity
	configBodies      map[string][]byte
	configOrder       []string
	stations          map[string]stationEntity
	stationBodies     map[string][]byte
	stationOrder      []string
	stationByName     map[string]string
	trains            map[string]trainEntity
	trainBodies       map[string][]byte
	trainOrder        []string
	routes            map[string]routeEntity
	routeBodies       map[string][]byte
	routeOrder        []string
	routeByPair       map[string][]string
	prices            map[string]priceEntity
	priceBodies       map[string][]byte
	priceOrder        []string
	priceByRouteTrain map[string]string
	trips             map[string]tripEntity
	tripBodies        map[string][]byte
	tripOrder         []string

	configList  listCache
	stationList listCache
	trainList   listCache
	routeList   listCache
	priceList   listCache
	tripList    listCache

	logFile *os.File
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

	server := &http.Server{
		Addr:              listenAddr,
		Handler:           st,
		ReadHeaderTimeout: 5 * time.Second,
	}
	if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatalf("serve: %v", err)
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
	return st, nil
}

func newSeededStore() *store {
	st := &store{
		configs:           map[string]configEntity{},
		configBodies:      map[string][]byte{},
		stations:          map[string]stationEntity{},
		stationBodies:     map[string][]byte{},
		stationByName:     map[string]string{},
		trains:            map[string]trainEntity{},
		trainBodies:       map[string][]byte{},
		routes:            map[string]routeEntity{},
		routeBodies:       map[string][]byte{},
		routeByPair:       map[string][]string{},
		prices:            map[string]priceEntity{},
		priceBodies:       map[string][]byte{},
		priceByRouteTrain: map[string]string{},
		trips:             map[string]tripEntity{},
		tripBodies:        map[string][]byte{},
	}
	var seed seedCatalog
	if err := json.Unmarshal([]byte(seedCatalogJSON), &seed); err != nil {
		panic(err)
	}
	for _, item := range seed.Configs {
		st.upsertConfig(item)
	}
	for _, item := range seed.Stations {
		st.upsertStation(item)
	}
	for _, item := range seed.Trains {
		st.upsertTrain(item)
	}
	for _, item := range seed.Routes {
		st.upsertRoute(item)
	}
	for _, item := range seed.Prices {
		st.upsertPrice(item)
	}
	for _, item := range seed.Trips {
		st.upsertTrip(item)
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

func (st *store) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	path := cleanPath(r.URL.Path)
	switch {
	case strings.HasPrefix(path, "/api/v1/configservice"):
		st.handleConfig(w, r, strings.TrimPrefix(path, "/api/v1/configservice"))
	case strings.HasPrefix(path, "/api/v1/stationservice"):
		st.handleStation(w, r, strings.TrimPrefix(path, "/api/v1/stationservice"))
	case strings.HasPrefix(path, "/api/v1/trainservice"):
		st.handleTrain(w, r, strings.TrimPrefix(path, "/api/v1/trainservice"))
	case strings.HasPrefix(path, "/api/v1/routeservice"):
		st.handleRoute(w, r, strings.TrimPrefix(path, "/api/v1/routeservice"))
	case strings.HasPrefix(path, "/api/v1/priceservice"):
		st.handlePrice(w, r, strings.TrimPrefix(path, "/api/v1/priceservice"))
	case strings.HasPrefix(path, "/api/v1/travelservice"):
		st.handleTravel(w, r, strings.TrimPrefix(path, "/api/v1/travelservice"))
	default:
		http.NotFound(w, r)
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

func (st *store) handleConfig(w http.ResponseWriter, r *http.Request, path string) {
	if r.Method == http.MethodGet && path == "/welcome" {
		writeText(w, "Welcome to [ Config Service ] !")
		return
	}
	if path == "/configs" {
		switch r.Method {
		case http.MethodGet:
			writeCachedJSON(w, http.StatusOK, st.configListBody())
		case http.MethodPost:
			var item configEntity
			if !decodeBody(w, r, &item) {
				return
			}
			body, err := st.mutate("config", item.Name, item, func() []byte {
				st.upsertConfig(item)
				return st.configBodies[item.Name]
			})
			if err != nil {
				writeError(w, err)
				return
			}
			writeCachedJSON(w, http.StatusCreated, body)
		case http.MethodPut:
			var item configEntity
			if !decodeBody(w, r, &item) {
				return
			}
			body, err := st.mutate("config", item.Name, item, func() []byte {
				st.upsertConfig(item)
				return st.configBodies[item.Name]
			})
			if err != nil {
				writeError(w, err)
				return
			}
			writeCachedJSON(w, http.StatusOK, body)
		default:
			methodNotAllowed(w, "GET, POST, PUT")
		}
		return
	}
	if strings.HasPrefix(path, "/configs/") {
		name := strings.TrimPrefix(path, "/configs/")
		switch r.Method {
		case http.MethodGet:
			st.mu.RLock()
			body, ok := st.configBodies[name]
			st.mu.RUnlock()
			if !ok {
				writeJSON(w, http.StatusOK, 0, "Not Found", nil)
				return
			}
			writeCachedJSON(w, http.StatusOK, body)
		case http.MethodDelete:
			if err := st.mutateDelete("config", name, func() { st.deleteConfig(name) }); err != nil {
				writeError(w, err)
				return
			}
			writeJSON(w, http.StatusOK, 1, "Success", nil)
		default:
			methodNotAllowed(w, "GET, DELETE")
		}
		return
	}
	http.NotFound(w, r)
}

func (st *store) handleStation(w http.ResponseWriter, r *http.Request, path string) {
	if r.Method == http.MethodGet && path == "/welcome" {
		writeText(w, "Welcome to [ Station Service ] !")
		return
	}
	if path == "/stations" {
		switch r.Method {
		case http.MethodGet:
			writeCachedJSON(w, http.StatusOK, st.stationListBody())
		case http.MethodPost:
			var item stationEntity
			if !decodeBody(w, r, &item) {
				return
			}
			body, err := st.mutate("station", item.ID, item, func() []byte {
				st.upsertStation(item)
				return st.stationBodies[item.ID]
			})
			if err != nil {
				writeError(w, err)
				return
			}
			writeCachedJSON(w, http.StatusCreated, body)
		case http.MethodPut:
			var item stationEntity
			if !decodeBody(w, r, &item) {
				return
			}
			body, err := st.mutate("station", item.ID, item, func() []byte {
				st.upsertStation(item)
				return st.stationBodies[item.ID]
			})
			if err != nil {
				writeError(w, err)
				return
			}
			writeCachedJSON(w, http.StatusOK, body)
		case http.MethodDelete:
			var item stationEntity
			if !decodeBody(w, r, &item) {
				return
			}
			if err := st.mutateDelete("station", item.ID, func() { st.deleteStation(item.ID) }); err != nil {
				writeError(w, err)
				return
			}
			writeJSON(w, http.StatusOK, 1, "Success", nil)
		default:
			methodNotAllowed(w, "GET, POST, PUT, DELETE")
		}
		return
	}
	if r.Method == http.MethodGet && strings.HasPrefix(path, "/stations/name/") {
		id := strings.TrimPrefix(path, "/stations/name/")
		st.mu.RLock()
		item, ok := st.stations[id]
		st.mu.RUnlock()
		if !ok {
			writeJSON(w, http.StatusOK, 0, "Not Found", nil)
			return
		}
		writeJSON(w, http.StatusOK, 1, "Success", item.Name)
		return
	}
	if r.Method == http.MethodGet && strings.HasPrefix(path, "/stations/id/") {
		name := strings.TrimPrefix(path, "/stations/id/")
		st.mu.RLock()
		id, ok := st.stationByName[name]
		st.mu.RUnlock()
		if !ok {
			writeJSON(w, http.StatusOK, 0, "Not Found", nil)
			return
		}
		writeJSON(w, http.StatusOK, 1, "Success", id)
		return
	}
	http.NotFound(w, r)
}

func (st *store) handleTrain(w http.ResponseWriter, r *http.Request, path string) {
	if r.Method == http.MethodGet && path == "/trains/welcome" {
		writeText(w, "Welcome to [ Train Service ] !")
		return
	}
	if path == "/trains" {
		switch r.Method {
		case http.MethodGet:
			writeCachedJSON(w, http.StatusOK, st.trainListBody())
		case http.MethodPost, http.MethodPut:
			var item trainEntity
			if !decodeBody(w, r, &item) {
				return
			}
			body, err := st.mutate("train", item.ID, item, func() []byte {
				st.upsertTrain(item)
				return st.trainBodies[item.ID]
			})
			if err != nil {
				writeError(w, err)
				return
			}
			writeCachedJSON(w, http.StatusOK, body)
		default:
			methodNotAllowed(w, "GET, POST, PUT")
		}
		return
	}
	if strings.HasPrefix(path, "/trains/") {
		id := strings.TrimPrefix(path, "/trains/")
		switch r.Method {
		case http.MethodGet:
			st.mu.RLock()
			body, ok := st.trainBodies[id]
			st.mu.RUnlock()
			if !ok {
				writeJSON(w, http.StatusOK, 0, "Not Found", nil)
				return
			}
			writeCachedJSON(w, http.StatusOK, body)
		case http.MethodDelete:
			if err := st.mutateDelete("train", id, func() { st.deleteTrain(id) }); err != nil {
				writeError(w, err)
				return
			}
			writeJSON(w, http.StatusOK, 1, "Success", nil)
		default:
			methodNotAllowed(w, "GET, DELETE")
		}
		return
	}
	http.NotFound(w, r)
}

func (st *store) handleRoute(w http.ResponseWriter, r *http.Request, path string) {
	if r.Method == http.MethodGet && path == "/welcome" {
		writeText(w, "Welcome to [ Route Service ] !")
		return
	}
	if path == "/routes" {
		switch r.Method {
		case http.MethodGet:
			writeCachedJSON(w, http.StatusOK, st.routeListBody())
		case http.MethodPost:
			var input routeWrite
			if !decodeBody(w, r, &input) {
				return
			}
			item, err := normalizeRoute(input)
			if err != nil {
				writeBadRequest(w, err)
				return
			}
			body, err := st.mutate("route", item.ID, item, func() []byte {
				st.upsertRoute(item)
				return st.routeBodies[item.ID]
			})
			if err != nil {
				writeError(w, err)
				return
			}
			writeCachedJSON(w, http.StatusOK, body)
		default:
			methodNotAllowed(w, "GET, POST")
		}
		return
	}
	if strings.HasPrefix(path, "/routes/") {
		parts := strings.Split(strings.TrimPrefix(path, "/routes/"), "/")
		switch {
		case r.Method == http.MethodGet && len(parts) == 1:
			st.mu.RLock()
			body, ok := st.routeBodies[parts[0]]
			st.mu.RUnlock()
			if !ok {
				writeJSON(w, http.StatusOK, 0, "Not Found", nil)
				return
			}
			writeCachedJSON(w, http.StatusOK, body)
		case r.Method == http.MethodDelete && len(parts) == 1:
			id := parts[0]
			if err := st.mutateDelete("route", id, func() { st.deleteRoute(id) }); err != nil {
				writeError(w, err)
				return
			}
			writeJSON(w, http.StatusOK, 1, "Success", nil)
		case r.Method == http.MethodGet && len(parts) == 2:
			start, terminal := parts[0], parts[1]
			st.mu.RLock()
			ids := st.routeByPair[routePairKey(start, terminal)]
			data := make([]routeEntity, 0, len(ids))
			for _, id := range ids {
				if item, ok := st.routes[id]; ok {
					data = append(data, item)
				}
			}
			st.mu.RUnlock()
			writeJSON(w, http.StatusOK, 1, "Success", data)
		default:
			methodNotAllowed(w, "GET, DELETE")
		}
		return
	}
	http.NotFound(w, r)
}

func (st *store) handlePrice(w http.ResponseWriter, r *http.Request, path string) {
	if r.Method == http.MethodGet && path == "/prices/welcome" {
		writeText(w, "Welcome to [ Price Service ] !")
		return
	}
	if path == "/prices" {
		switch r.Method {
		case http.MethodGet:
			writeCachedJSON(w, http.StatusOK, st.priceListBody())
		case http.MethodPost:
			var item priceEntity
			if !decodeBody(w, r, &item) {
				return
			}
			body, err := st.mutate("price", item.ID, item, func() []byte {
				st.upsertPrice(item)
				return st.priceBodies[item.ID]
			})
			if err != nil {
				writeError(w, err)
				return
			}
			writeCachedJSON(w, http.StatusCreated, body)
		case http.MethodPut:
			var item priceEntity
			if !decodeBody(w, r, &item) {
				return
			}
			body, err := st.mutate("price", item.ID, item, func() []byte {
				st.upsertPrice(item)
				return st.priceBodies[item.ID]
			})
			if err != nil {
				writeError(w, err)
				return
			}
			writeCachedJSON(w, http.StatusOK, body)
		case http.MethodDelete:
			var item priceEntity
			if !decodeBody(w, r, &item) {
				return
			}
			key := item.ID
			if key == "" {
				key = priceIndexKey(item.RouteID, item.TrainType)
			}
			if err := st.mutateDelete("price", key, func() { st.deletePrice(item) }); err != nil {
				writeError(w, err)
				return
			}
			writeJSON(w, http.StatusOK, 1, "Success", nil)
		default:
			methodNotAllowed(w, "GET, POST, PUT, DELETE")
		}
		return
	}
	if r.Method == http.MethodGet && strings.HasPrefix(path, "/prices/") {
		parts := strings.Split(strings.TrimPrefix(path, "/prices/"), "/")
		if len(parts) != 2 {
			http.NotFound(w, r)
			return
		}
		st.mu.RLock()
		id, ok := st.priceByRouteTrain[priceIndexKey(parts[0], parts[1])]
		body, itemOK := st.priceBodies[id]
		st.mu.RUnlock()
		if !ok || !itemOK {
			writeJSON(w, http.StatusOK, 0, "Not Found", nil)
			return
		}
		writeCachedJSON(w, http.StatusOK, body)
		return
	}
	http.NotFound(w, r)
}

func (st *store) handleTravel(w http.ResponseWriter, r *http.Request, path string) {
	if r.Method == http.MethodGet && path == "/welcome" {
		writeText(w, "Welcome to [ Travel Service ] !")
		return
	}
	if path == "/trips" {
		switch r.Method {
		case http.MethodGet:
			writeCachedJSON(w, http.StatusOK, st.tripListBody())
		case http.MethodPost:
			item, ok := decodeTrip(w, r)
			if !ok {
				return
			}
			body, err := st.mutate("travel", tripKey(item.TripID), item, func() []byte {
				st.upsertTrip(item)
				return st.tripBodies[tripKey(item.TripID)]
			})
			if err != nil {
				writeError(w, err)
				return
			}
			writeCachedJSON(w, http.StatusCreated, body)
		case http.MethodPut:
			item, ok := decodeTrip(w, r)
			if !ok {
				return
			}
			body, err := st.mutate("travel", tripKey(item.TripID), item, func() []byte {
				st.upsertTrip(item)
				return st.tripBodies[tripKey(item.TripID)]
			})
			if err != nil {
				writeError(w, err)
				return
			}
			writeCachedJSON(w, http.StatusOK, body)
		default:
			methodNotAllowed(w, "GET, POST, PUT")
		}
		return
	}
	if strings.HasPrefix(path, "/trips/") {
		key := strings.TrimPrefix(path, "/trips/")
		switch r.Method {
		case http.MethodGet:
			st.mu.RLock()
			body, ok := st.tripBodies[key]
			st.mu.RUnlock()
			if !ok {
				writeJSON(w, http.StatusOK, 0, "Not Found", nil)
				return
			}
			writeCachedJSON(w, http.StatusOK, body)
		case http.MethodDelete:
			if err := st.mutateDelete("travel", key, func() { st.deleteTrip(key) }); err != nil {
				writeError(w, err)
				return
			}
			writeJSON(w, http.StatusOK, 1, "Success", nil)
		default:
			methodNotAllowed(w, "GET, DELETE")
		}
		return
	}
	http.NotFound(w, r)
}

func decodeBody(w http.ResponseWriter, r *http.Request, target interface{}) bool {
	defer r.Body.Close()
	if err := json.NewDecoder(r.Body).Decode(target); err != nil {
		writeBadRequest(w, err)
		return false
	}
	return true
}

func decodeTrip(w http.ResponseWriter, r *http.Request) (tripEntity, bool) {
	var input tripWrite
	if !decodeBody(w, r, &input) {
		return tripEntity{}, false
	}
	id, err := parseTripID(input.TripID)
	if err != nil {
		writeBadRequest(w, err)
		return tripEntity{}, false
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
	}, true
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

func (st *store) mutate(service, key string, value interface{}, apply func() []byte) ([]byte, error) {
	data, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	event, err := json.Marshal(persistRecord{Op: "upsert", Service: service, Key: key, Data: data})
	if err != nil {
		return nil, err
	}
	return st.persistThenApply(event, apply)
}

func (st *store) mutateDelete(service, key string, apply func()) error {
	event, err := json.Marshal(persistRecord{Op: "delete", Service: service, Key: key})
	if err != nil {
		return err
	}
	_, err = st.persistThenApply(event, func() []byte {
		apply()
		return nil
	})
	return err
}

func (st *store) persistThenApply(event []byte, apply func() []byte) ([]byte, error) {
	st.logMu.Lock()
	defer st.logMu.Unlock()

	if err := st.appendDurable(event); err != nil {
		return nil, err
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	body := apply()
	return body, nil
}

func (st *store) appendDurable(event []byte) error {
	if st.logFile == nil {
		return nil
	}
	event = append(event, '\n')
	if _, err := st.logFile.Write(event); err != nil {
		return err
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
			st.upsertConfig(item)
		}
	case "station":
		if event.Op == "delete" {
			st.deleteStation(event.Key)
			return
		}
		var item stationEntity
		if json.Unmarshal(event.Data, &item) == nil {
			st.upsertStation(item)
		}
	case "train":
		if event.Op == "delete" {
			st.deleteTrain(event.Key)
			return
		}
		var item trainEntity
		if json.Unmarshal(event.Data, &item) == nil {
			st.upsertTrain(item)
		}
	case "route":
		if event.Op == "delete" {
			st.deleteRoute(event.Key)
			return
		}
		var item routeEntity
		if json.Unmarshal(event.Data, &item) == nil {
			st.upsertRoute(item)
		}
	case "price":
		if event.Op == "delete" {
			st.deletePriceByKey(event.Key)
			return
		}
		var item priceEntity
		if json.Unmarshal(event.Data, &item) == nil {
			st.upsertPrice(item)
		}
	case "travel":
		if event.Op == "delete" {
			st.deleteTrip(event.Key)
			return
		}
		var item tripEntity
		if json.Unmarshal(event.Data, &item) == nil {
			st.upsertTrip(item)
		}
	}
}

func (st *store) upsertConfig(item configEntity) {
	if _, exists := st.configs[item.Name]; !exists {
		st.configOrder = append(st.configOrder, item.Name)
	}
	st.configs[item.Name] = item
	st.configBodies[item.Name] = encodeSuccessJSON(item)
	st.configList.markDirty()
}

func (st *store) deleteConfig(name string) {
	delete(st.configs, name)
	delete(st.configBodies, name)
	st.configOrder = removeKey(st.configOrder, name)
	st.configList.markDirty()
}

func (st *store) upsertStation(item stationEntity) {
	if old, exists := st.stations[item.ID]; exists {
		delete(st.stationByName, old.Name)
	} else {
		st.stationOrder = append(st.stationOrder, item.ID)
	}
	st.stations[item.ID] = item
	st.stationBodies[item.ID] = encodeSuccessJSON(item)
	st.stationByName[item.Name] = item.ID
	st.stationList.markDirty()
}

func (st *store) deleteStation(id string) {
	if old, ok := st.stations[id]; ok {
		delete(st.stationByName, old.Name)
	}
	delete(st.stations, id)
	delete(st.stationBodies, id)
	st.stationOrder = removeKey(st.stationOrder, id)
	st.stationList.markDirty()
}

func (st *store) upsertTrain(item trainEntity) {
	if _, exists := st.trains[item.ID]; !exists {
		st.trainOrder = append(st.trainOrder, item.ID)
	}
	st.trains[item.ID] = item
	st.trainBodies[item.ID] = encodeSuccessJSON(item)
	st.trainList.markDirty()
}

func (st *store) deleteTrain(id string) {
	delete(st.trains, id)
	delete(st.trainBodies, id)
	st.trainOrder = removeKey(st.trainOrder, id)
	st.trainList.markDirty()
}

func (st *store) upsertRoute(item routeEntity) {
	old, exists := st.routes[item.ID]
	if !exists {
		st.routeOrder = append(st.routeOrder, item.ID)
	}
	st.routes[item.ID] = item
	st.routeBodies[item.ID] = encodeSuccessJSON(item)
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
	st.routeOrder = removeKey(st.routeOrder, id)
	if ok {
		st.rebuildRoutePair(routePairKey(old.StartStationID, old.TerminalStationID))
	}
	st.routeList.markDirty()
}

func (st *store) upsertPrice(item priceEntity) {
	if old, exists := st.prices[item.ID]; exists {
		delete(st.priceByRouteTrain, priceIndexKey(old.RouteID, old.TrainType))
	} else {
		st.priceOrder = append(st.priceOrder, item.ID)
	}
	st.prices[item.ID] = item
	st.priceBodies[item.ID] = encodeSuccessJSON(item)
	st.priceByRouteTrain[priceIndexKey(item.RouteID, item.TrainType)] = item.ID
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
		delete(st.prices, key)
		delete(st.priceBodies, key)
		st.priceOrder = removeKey(st.priceOrder, key)
		st.priceList.markDirty()
		return
	}
	if id, ok := st.priceByRouteTrain[key]; ok {
		st.deletePriceByKey(id)
	}
}

func (st *store) upsertTrip(item tripEntity) {
	key := tripKey(item.TripID)
	if _, exists := st.trips[key]; !exists {
		st.tripOrder = append(st.tripOrder, key)
	}
	st.trips[key] = item
	st.tripBodies[key] = encodeSuccessJSON(item)
	st.tripList.markDirty()
}

func (st *store) deleteTrip(key string) {
	delete(st.trips, key)
	delete(st.tripBodies, key)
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
		data, version := st.configListSnapshot()
		return version, encodeSuccessJSON(data)
	})
}

func (st *store) stationListBody() []byte {
	return st.stationList.rebuild(func() (uint64, []byte) {
		data, version := st.stationListSnapshot()
		return version, encodeSuccessJSON(data)
	})
}

func (st *store) trainListBody() []byte {
	return st.trainList.rebuild(func() (uint64, []byte) {
		data, version := st.trainListSnapshot()
		return version, encodeSuccessJSON(data)
	})
}

func (st *store) routeListBody() []byte {
	return st.routeList.rebuild(func() (uint64, []byte) {
		data, version := st.routeListSnapshot()
		return version, encodeSuccessJSON(data)
	})
}

func (st *store) priceListBody() []byte {
	return st.priceList.rebuild(func() (uint64, []byte) {
		data, version := st.priceListSnapshot()
		return version, encodeSuccessJSON(data)
	})
}

func (st *store) tripListBody() []byte {
	return st.tripList.rebuild(func() (uint64, []byte) {
		data, version := st.tripListSnapshot()
		return version, encodeSuccessJSON(data)
	})
}

func (st *store) configListSnapshot() ([]configEntity, uint64) {
	st.mu.RLock()
	defer st.mu.RUnlock()
	data := make([]configEntity, 0, len(st.configOrder))
	for _, key := range st.configOrder {
		if item, ok := st.configs[key]; ok {
			data = append(data, item)
		}
	}
	return data, st.configList.version.Load()
}

func (st *store) stationListSnapshot() ([]stationEntity, uint64) {
	st.mu.RLock()
	defer st.mu.RUnlock()
	data := make([]stationEntity, 0, len(st.stationOrder))
	for _, key := range st.stationOrder {
		if item, ok := st.stations[key]; ok {
			data = append(data, item)
		}
	}
	return data, st.stationList.version.Load()
}

func (st *store) trainListSnapshot() ([]trainEntity, uint64) {
	st.mu.RLock()
	defer st.mu.RUnlock()
	data := make([]trainEntity, 0, len(st.trainOrder))
	for _, key := range st.trainOrder {
		if item, ok := st.trains[key]; ok {
			data = append(data, item)
		}
	}
	return data, st.trainList.version.Load()
}

func (st *store) routeListSnapshot() ([]routeEntity, uint64) {
	st.mu.RLock()
	defer st.mu.RUnlock()
	data := make([]routeEntity, 0, len(st.routeOrder))
	for _, key := range st.routeOrder {
		if item, ok := st.routes[key]; ok {
			data = append(data, item)
		}
	}
	return data, st.routeList.version.Load()
}

func (st *store) priceListSnapshot() ([]priceEntity, uint64) {
	st.mu.RLock()
	defer st.mu.RUnlock()
	data := make([]priceEntity, 0, len(st.priceOrder))
	for _, key := range st.priceOrder {
		if item, ok := st.prices[key]; ok {
			data = append(data, item)
		}
	}
	return data, st.priceList.version.Load()
}

func (st *store) tripListSnapshot() ([]tripEntity, uint64) {
	st.mu.RLock()
	defer st.mu.RUnlock()
	data := make([]tripEntity, 0, len(st.tripOrder))
	for _, key := range st.tripOrder {
		if item, ok := st.trips[key]; ok {
			data = append(data, item)
		}
	}
	return data, st.tripList.version.Load()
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
		return
	}
	st.routeByPair[pair] = ids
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

func writeText(w http.ResponseWriter, body string) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(body))
}

func writeJSON(w http.ResponseWriter, statusCode int, appStatus int, msg string, data interface{}) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(statusCode)
	_ = json.NewEncoder(w).Encode(envelope{Status: appStatus, Msg: msg, Data: data})
}

func writeCachedJSON(w http.ResponseWriter, statusCode int, body []byte) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(statusCode)
	_, _ = w.Write(body)
}

func encodeSuccessJSON(data interface{}) []byte {
	body, err := json.Marshal(envelope{Status: 1, Msg: "Success", Data: data})
	if err != nil {
		panic(err)
	}
	return append(body, '\n')
}

func writeBadRequest(w http.ResponseWriter, err error) {
	writeJSON(w, http.StatusBadRequest, 0, err.Error(), nil)
}

func writeError(w http.ResponseWriter, err error) {
	writeJSON(w, http.StatusInternalServerError, 0, err.Error(), nil)
}

func methodNotAllowed(w http.ResponseWriter, allow string) {
	w.Header().Set("Allow", allow)
	writeJSON(w, http.StatusMethodNotAllowed, 0, "Method Not Allowed", nil)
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
