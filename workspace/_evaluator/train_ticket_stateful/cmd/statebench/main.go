package main

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	mathrand "math/rand"
	"net"
	"net/http"
	"net/url"
	"os"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const maxResponseBytes = 16 << 20

type options struct {
	baseURL     string
	targets     targetFlags
	rate        float64
	duration    time.Duration
	warmup      time.Duration
	concurrency int
	records     int
	timeout     time.Duration
	outputJSON  string
}

type envelope struct {
	Status int             `json:"status"`
	Msg    string          `json:"msg"`
	Data   json.RawMessage `json:"data"`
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

type routeInput struct {
	ID           string `json:"id"`
	StartStation string `json:"startStation"`
	EndStation   string `json:"endStation"`
	StationList  string `json:"stationList"`
	DistanceList string `json:"distanceList"`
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

type tripInput struct {
	TripID            string `json:"tripId"`
	TrainTypeID       string `json:"trainTypeId"`
	RouteID           string `json:"routeId"`
	StartingTime      int64  `json:"startingTime"`
	StartingStationID string `json:"startingStationId"`
	StationsID        string `json:"stationsId"`
	TerminalStationID string `json:"terminalStationId"`
	EndTime           int64  `json:"endTime"`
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

type record struct {
	mu      sync.Mutex
	config  configEntity
	station stationEntity
	train   trainEntity
	routeIn routeInput
	route   routeEntity
	price   priceEntity
	tripIn  tripInput
	trip    tripEntity
}

type apiClient struct {
	bases map[string]*url.URL
	http  *http.Client
	token string
}

type targetFlags map[string]string

func (targets *targetFlags) String() string {
	if targets == nil {
		return ""
	}
	keys := make([]string, 0, len(*targets))
	for key := range *targets {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, key := range keys {
		parts = append(parts, key+"="+(*targets)[key])
	}
	return strings.Join(parts, ",")
}

func (targets *targetFlags) Set(value string) error {
	name, address, ok := strings.Cut(value, "=")
	if !ok || name == "" || address == "" {
		return fmt.Errorf("target must be NAME=URL")
	}
	allowed := map[string]bool{"config": true, "station": true, "train": true, "travel": true, "route": true, "price": true}
	if !allowed[name] {
		return fmt.Errorf("unknown target %q", name)
	}
	if *targets == nil {
		*targets = make(targetFlags)
	}
	(*targets)[name] = address
	return nil
}

type operationResult struct {
	name          string
	latency       time.Duration
	queueWait     time.Duration
	httpRequests  int
	responseBytes int64
	err           error
}

type sample struct {
	latencyMS   float64
	queueWaitMS float64
}

type operationSummary struct {
	Operations    int64             `json:"operations"`
	Successful    int64             `json:"successful_operations"`
	Failed        int64             `json:"failed_operations"`
	HTTPRequests  int64             `json:"http_requests"`
	ResponseBytes int64             `json:"response_bytes"`
	ByOperation   map[string]int64  `json:"by_operation"`
	Errors        map[string]int64  `json:"errors"`
	LatencyMS     percentileSummary `json:"latency_ms"`
	QueueWaitMS   percentileSummary `json:"queue_wait_ms"`
}

type percentileSummary struct {
	Mean float64 `json:"mean"`
	P50  float64 `json:"p50"`
	P95  float64 `json:"p95"`
	P99  float64 `json:"p99"`
	Max  float64 `json:"max"`
}

type benchmarkResult struct {
	SchemaVersion              int              `json:"schema_version"`
	WorkloadName               string           `json:"workload_name"`
	Valid                      bool             `json:"valid"`
	PrimaryMetric              string           `json:"primary_metric"`
	PrimaryValue               float64          `json:"primary_value"`
	VibeSysScore               float64          `json:"vibesys_score"`
	TargetOperationsPerSecond  float64          `json:"target_operations_per_second"`
	OfferedOperationsPerSecond float64          `json:"offered_operations_per_second"`
	DurationSeconds            float64          `json:"duration_seconds"`
	Concurrency                int              `json:"concurrency"`
	RandomNamespaceHash        string           `json:"random_namespace_sha256"`
	Summary                    operationSummary `json:"summary"`
}

func main() {
	opts := parseFlags()
	result, err := run(opts)
	if err != nil {
		fmt.Fprintf(os.Stderr, "statebench: %v\n", err)
		os.Exit(1)
	}
	encoded, err := json.MarshalIndent(result, "", "  ")
	if err != nil {
		fmt.Fprintf(os.Stderr, "statebench: encode result: %v\n", err)
		os.Exit(1)
	}
	encoded = append(encoded, '\n')
	if opts.outputJSON != "" {
		if err := os.WriteFile(opts.outputJSON, encoded, 0o600); err != nil {
			fmt.Fprintf(os.Stderr, "statebench: write result: %v\n", err)
			os.Exit(1)
		}
	}
	os.Stdout.Write(encoded)
}

func parseFlags() options {
	var opts options
	var durationSeconds float64
	var warmupSeconds float64
	var timeoutSeconds float64
	flag.StringVar(&opts.baseURL, "base-url", "http://127.0.0.1:18080", "candidate base URL")
	flag.Var(&opts.targets, "target", "override a service target as NAME=URL (repeatable)")
	flag.Float64Var(&opts.rate, "rate", 0, "maximum logical operations per second (zero saturates workers)")
	flag.Float64Var(&durationSeconds, "duration", 10, "measured duration in seconds")
	flag.Float64Var(&warmupSeconds, "warmup", 2, "warmup duration in seconds")
	flag.IntVar(&opts.concurrency, "concurrency", 1024, "maximum concurrent logical operations")
	flag.IntVar(&opts.records, "records", 32, "random persistent record graphs")
	flag.Float64Var(&timeoutSeconds, "timeout", 5, "per-request timeout in seconds")
	flag.StringVar(&opts.outputJSON, "output-json", "", "structured result path")
	flag.Parse()
	if opts.rate < 0 || durationSeconds <= 0 || warmupSeconds < 0 || opts.concurrency < 1 || opts.records < 2 || timeoutSeconds <= 0 {
		fmt.Fprintln(os.Stderr, "statebench: invalid non-positive workload option")
		os.Exit(2)
	}
	opts.duration = time.Duration(durationSeconds * float64(time.Second))
	opts.warmup = time.Duration(warmupSeconds * float64(time.Second))
	opts.timeout = time.Duration(timeoutSeconds * float64(time.Second))
	return opts
}

func run(opts options) (_ benchmarkResult, returnedErr error) {
	bases := make(map[string]*url.URL, 6)
	for _, service := range []string{"config", "station", "train", "travel", "route", "price"} {
		address := opts.baseURL
		if override, ok := opts.targets[service]; ok {
			address = override
		}
		base, err := url.Parse(address)
		if err != nil || base.Scheme == "" || base.Host == "" {
			return benchmarkResult{}, fmt.Errorf("invalid %s base URL %q", service, address)
		}
		bases[service] = base
	}
	transport := &http.Transport{
		DialContext:           (&net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
		MaxIdleConns:          opts.concurrency * 2,
		MaxIdleConnsPerHost:   opts.concurrency * 2,
		MaxConnsPerHost:       opts.concurrency,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   5 * time.Second,
		ExpectContinueTimeout: time.Second,
	}
	client := &apiClient{
		bases: bases,
		http:  &http.Client{Transport: transport, Timeout: opts.timeout},
		token: makeAdminToken(time.Now()),
	}
	defer transport.CloseIdleConnections()

	namespace, seed, err := randomNamespace()
	if err != nil {
		return benchmarkResult{}, err
	}
	records := makeRecords(namespace, seed, opts.records)
	prepared := 0
	defer func() {
		cleanupErr := cleanup(client, records[:prepared])
		if returnedErr == nil && cleanupErr != nil {
			returnedErr = cleanupErr
		}
	}()
	for index := range records {
		if err := createRecord(client, &records[index]); err != nil {
			return benchmarkResult{}, fmt.Errorf("prepare record %d: %w", index, err)
		}
		prepared++
	}

	if opts.warmup > 0 {
		if _, _, err := executeLoad(client, records, opts, opts.warmup, false, seed^0x9e3779b97f4a7c15); err != nil {
			return benchmarkResult{}, fmt.Errorf("warmup: %w", err)
		}
	}
	summary, elapsed, err := executeLoad(client, records, opts, opts.duration, true, seed)
	if err != nil {
		return benchmarkResult{}, err
	}
	elapsedSeconds := elapsed.Seconds()
	primary := float64(summary.Successful) / elapsedSeconds
	offered := float64(summary.Operations) / elapsedSeconds
	valid := summary.Failed == 0
	if !valid {
		return benchmarkResult{}, fmt.Errorf(
			"invalid result: offered=%.2f rate_limit=%.2f failures=%d",
			offered,
			opts.rate,
			summary.Failed,
		)
	}
	hash := sha256.Sum256([]byte(namespace))
	return benchmarkResult{
		SchemaVersion:              1,
		WorkloadName:               "train-ticket-stateful-randomized",
		Valid:                      true,
		PrimaryMetric:              "successful_logical_operations_per_second",
		PrimaryValue:               primary,
		VibeSysScore:               primary,
		TargetOperationsPerSecond:  opts.rate,
		OfferedOperationsPerSecond: offered,
		DurationSeconds:            elapsedSeconds,
		Concurrency:                opts.concurrency,
		RandomNamespaceHash:        fmt.Sprintf("%x", hash[:]),
		Summary:                    summary,
	}, nil
}

func randomNamespace() (string, uint64, error) {
	var raw [24]byte
	if _, err := io.ReadFull(rand.Reader, raw[:]); err != nil {
		return "", 0, fmt.Errorf("random namespace: %w", err)
	}
	return "vb" + base64.RawURLEncoding.EncodeToString(raw[:12]), binary.LittleEndian.Uint64(raw[12:20]), nil
}

func makeRecords(namespace string, seed uint64, count int) []record {
	rng := mathrand.New(mathrand.NewSource(int64(seed)))
	records := make([]record, count)
	for index := range records {
		token := fmt.Sprintf("%s%03x%08x", namespace, index, rng.Uint32())
		station := stationEntity{ID: token + "s", Name: "Station " + token, StayTime: 1 + rng.Intn(40)}
		train := trainEntity{ID: "T" + token, EconomyClass: 100 + rng.Intn(800), ConfortClass: 50 + rng.Intn(250), AverageSpeed: 80 + rng.Intn(270)}
		routeID := deterministicUUID(rng)
		distance := 100 + rng.Intn(1700)
		route := routeEntity{ID: routeID, Stations: []string{station.ID, "shanghai"}, Distances: []int{0, distance}, StartStationID: station.ID, TerminalStationID: "shanghai"}
		routeIn := routeInput{ID: routeID, StartStation: station.ID, EndStation: "shanghai", StationList: station.ID + ",shanghai", DistanceList: fmt.Sprintf("0,%d", distance)}
		price := priceEntity{ID: deterministicUUID(rng), TrainType: train.ID, RouteID: routeID, BasicPriceRate: 0.1 + rng.Float64()*0.8, FirstClassPriceRate: 0.9 + rng.Float64()}
		kind := "G"
		if rng.Intn(2) == 0 {
			kind = "D"
		}
		number := fmt.Sprintf("%07d", 1_000_000+rng.Intn(8_999_999))
		tripString := kind + number
		start := int64(1_700_000_000_000 + rng.Intn(100_000_000))
		tripIn := tripInput{TripID: tripString, TrainTypeID: train.ID, RouteID: routeID, StartingTime: start, StartingStationID: station.ID, StationsID: "shanghai", TerminalStationID: "shanghai", EndTime: start + int64(time.Hour/time.Millisecond)}
		trip := tripEntity{TripID: tripID{Type: kind, Number: number}, TrainTypeID: train.ID, RouteID: routeID, StartingTime: start, StartingStationID: station.ID, StationsID: "shanghai", TerminalStationID: "shanghai", EndTime: tripIn.EndTime}
		records[index] = record{
			config:  configEntity{Name: token + "Config", Value: token + "-v0", Description: "benchmark " + token},
			station: station,
			train:   train,
			routeIn: routeIn,
			route:   route,
			price:   price,
			tripIn:  tripIn,
			trip:    trip,
		}
	}
	return records
}

func deterministicUUID(rng *mathrand.Rand) string {
	var raw [16]byte
	for index := range raw {
		raw[index] = byte(rng.Intn(256))
	}
	raw[6] = (raw[6] & 0x0f) | 0x40
	raw[8] = (raw[8] & 0x3f) | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x",
		binary.BigEndian.Uint32(raw[0:4]),
		binary.BigEndian.Uint16(raw[4:6]),
		binary.BigEndian.Uint16(raw[6:8]),
		binary.BigEndian.Uint16(raw[8:10]),
		raw[10:16],
	)
}

func makeAdminToken(now time.Time) string {
	header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"HS256","typ":"JWT"}`))
	header = strings.ReplaceAll(header, `\\`, "")
	claims, _ := json.Marshal(map[string]any{
		"sub":   "vibesys-benchmark",
		"roles": []string{"ROLE_ADMIN"},
		"id":    "vibesys-benchmark",
		"iat":   now.Unix(),
		"exp":   now.Add(time.Hour).Unix(),
	})
	payload := base64.RawURLEncoding.EncodeToString(claims)
	input := header + "." + payload
	mac := hmac.New(sha256.New, []byte("secret"))
	mac.Write([]byte(input))
	return input + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func (client *apiClient) request(ctx context.Context, method, path string, body any) (envelope, int64, error) {
	var reader io.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return envelope{}, 0, err
		}
		reader = bytes.NewReader(encoded)
	}
	base, err := client.baseForPath(path)
	if err != nil {
		return envelope{}, 0, err
	}
	endpoint := base.ResolveReference(&url.URL{Path: path})
	request, err := http.NewRequestWithContext(ctx, method, endpoint.String(), reader)
	if err != nil {
		return envelope{}, 0, err
	}
	request.Header.Set("Accept", "application/json")
	request.Header.Set("Authorization", "Bearer "+client.token)
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	response, err := client.http.Do(request)
	if err != nil {
		return envelope{}, 0, err
	}
	defer response.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(response.Body, maxResponseBytes+1))
	if err != nil {
		return envelope{}, 0, err
	}
	if len(raw) > maxResponseBytes {
		return envelope{}, int64(len(raw)), errors.New("response too large")
	}
	expectedHTTP := http.StatusOK
	if method == http.MethodPost && (strings.Contains(path, "configservice/configs") || strings.Contains(path, "stationservice/stations") || strings.Contains(path, "travelservice/trips") || strings.Contains(path, "priceservice/prices")) {
		expectedHTTP = http.StatusCreated
	}
	if response.StatusCode != expectedHTTP {
		return envelope{}, int64(len(raw)), fmt.Errorf("%s %s: HTTP %d, expected %d", method, path, response.StatusCode, expectedHTTP)
	}
	var result envelope
	if err := json.Unmarshal(raw, &result); err != nil {
		return envelope{}, int64(len(raw)), fmt.Errorf("%s %s: decode envelope: %w", method, path, err)
	}
	if result.Status != 1 {
		return result, int64(len(raw)), fmt.Errorf("%s %s: application status=%d msg=%q", method, path, result.Status, result.Msg)
	}
	return result, int64(len(raw)), nil
}

func (client *apiClient) baseForPath(path string) (*url.URL, error) {
	for _, service := range []string{"config", "station", "train", "travel", "route", "price"} {
		if strings.Contains(path, "/"+service+"service/") {
			return client.bases[service], nil
		}
	}
	return nil, fmt.Errorf("cannot map path to service target: %s", path)
}

func createRecord(client *apiClient, item *record) error {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	operations := []struct {
		method string
		path   string
		body   any
	}{
		{http.MethodPost, "/api/v1/configservice/configs", item.config},
		{http.MethodPost, "/api/v1/stationservice/stations", item.station},
		{http.MethodPost, "/api/v1/trainservice/trains", item.train},
		{http.MethodPost, "/api/v1/routeservice/routes", item.routeIn},
		{http.MethodPost, "/api/v1/priceservice/prices", item.price},
		{http.MethodPost, "/api/v1/travelservice/trips", item.tripIn},
	}
	for _, operation := range operations {
		if _, _, err := client.request(ctx, operation.method, operation.path, operation.body); err != nil {
			return err
		}
	}
	return nil
}

func cleanup(client *apiClient, records []record) error {
	var firstErr error
	for index := len(records) - 1; index >= 0; index-- {
		item := &records[index]
		operations := []struct {
			method string
			path   string
			body   any
		}{
			{http.MethodDelete, "/api/v1/travelservice/trips/" + item.tripIn.TripID, nil},
			{http.MethodDelete, "/api/v1/priceservice/prices", item.price},
			{http.MethodDelete, "/api/v1/routeservice/routes/" + item.route.ID, nil},
			{http.MethodDelete, "/api/v1/trainservice/trains/" + item.train.ID, nil},
			{http.MethodDelete, "/api/v1/stationservice/stations", item.station},
			{http.MethodDelete, "/api/v1/configservice/configs/" + url.PathEscape(item.config.Name), nil},
		}
		for _, operation := range operations {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			_, _, err := client.request(ctx, operation.method, operation.path, operation.body)
			cancel()
			if err != nil && firstErr == nil {
				firstErr = err
			}
		}
	}
	return firstErr
}

func executeLoad(client *apiClient, records []record, opts options, duration time.Duration, measured bool, seed uint64) (operationSummary, time.Duration, error) {
	results := make(chan operationResult, opts.concurrency*2)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	start := time.Now().Add(200 * time.Millisecond)
	stop := start.Add(duration)
	var sequence atomic.Uint64
	var workers sync.WaitGroup
	workers.Add(opts.concurrency)
	for worker := 0; worker < opts.concurrency; worker++ {
		go func(workerID int) {
			defer workers.Done()
			rng := mathrand.New(mathrand.NewSource(int64(seed) ^ int64(workerID+1)*0x5deece66d))
			if delay := time.Until(start); delay > 0 {
				time.Sleep(delay)
			}
			for time.Now().Before(stop) {
				index := sequence.Add(1) - 1
				scheduled := time.Now()
				if opts.rate > 0 {
					scheduled = start.Add(time.Duration(float64(index) / opts.rate * float64(time.Second)))
					if !scheduled.Before(stop) {
						return
					}
					if delay := time.Until(scheduled); delay > 0 {
						time.Sleep(delay)
					}
					if time.Now().After(stop) {
						return
					}
				}
				begin := time.Now()
				result := invokeOperation(ctx, client, records, rng, index, scheduled)
				result.latency = time.Since(scheduled)
				result.queueWait = begin.Sub(scheduled)
				results <- result
			}
		}(worker)
	}
	go func() {
		workers.Wait()
		close(results)
	}()

	summary := operationSummary{ByOperation: map[string]int64{}, Errors: map[string]int64{}}
	latencies := make([]float64, 0, 100_000)
	queueWaits := make([]float64, 0, 100_000)
	for result := range results {
		summary.Operations++
		summary.HTTPRequests += int64(result.httpRequests)
		summary.ResponseBytes += result.responseBytes
		summary.ByOperation[result.name]++
		if result.err != nil {
			summary.Failed++
			summary.Errors[classifyError(result.err)]++
			continue
		}
		summary.Successful++
		if measured {
			latencies = append(latencies, float64(result.latency)/float64(time.Millisecond))
			queueWaits = append(queueWaits, float64(result.queueWait)/float64(time.Millisecond))
		}
	}
	summary.LatencyMS = summarize(latencies)
	summary.QueueWaitMS = summarize(queueWaits)
	elapsed := time.Since(start)
	if elapsed < duration {
		elapsed = duration
	}
	return summary, elapsed, nil
}

func invokeOperation(ctx context.Context, client *apiClient, records []record, rng *mathrand.Rand, counter uint64, scheduled time.Time) operationResult {
	item := &records[rng.Intn(len(records))]
	choice := rng.Intn(100)
	if choice < 35 {
		return invokeList(ctx, client, item, rng)
	}
	if choice < 60 {
		return invokeRead(ctx, client, item, rng)
	}
	if choice < 95 {
		return invokeUpdateRead(ctx, client, item, rng)
	}
	return invokeEphemeralConfig(ctx, client, rng, counter, scheduled)
}

func invokeList(ctx context.Context, client *apiClient, item *record, rng *mathrand.Rand) operationResult {
	services := []string{"configservice/configs", "stationservice/stations", "trainservice/trains", "travelservice/trips", "routeservice/routes", "priceservice/prices"}
	service := services[rng.Intn(len(services))]
	env, size, err := client.request(ctx, http.MethodGet, "/api/v1/"+service, nil)
	if err == nil {
		var data []map[string]any
		if decodeErr := json.Unmarshal(env.Data, &data); decodeErr != nil || len(data) == 0 {
			err = fmt.Errorf("list %s returned invalid/empty data: %v", service, decodeErr)
		}
	}
	return operationResult{name: "list_" + strings.Split(service, "/")[0], httpRequests: 1, responseBytes: size, err: err}
}

func invokeRead(ctx context.Context, client *apiClient, item *record, rng *mathrand.Rand) operationResult {
	item.mu.Lock()
	defer item.mu.Unlock()
	return readLocked(ctx, client, item, rng.Intn(6))
}

func readLocked(ctx context.Context, client *apiClient, item *record, kind int) operationResult {
	var path string
	var expected any
	name := ""
	switch kind {
	case 0:
		name, path, expected = "read_config", "/api/v1/configservice/configs/"+url.PathEscape(item.config.Name), item.config
	case 1:
		name, path, expected = "read_station", "/api/v1/stationservice/stations/name/"+item.station.ID, item.station.Name
	case 2:
		name, path, expected = "read_train", "/api/v1/trainservice/trains/"+item.train.ID, item.train
	case 3:
		name, path, expected = "read_route", "/api/v1/routeservice/routes/"+item.route.ID, item.route
	case 4:
		name, path, expected = "read_price", "/api/v1/priceservice/prices/"+item.price.RouteID+"/"+item.price.TrainType, item.price
	default:
		name, path, expected = "read_trip", "/api/v1/travelservice/trips/"+item.tripIn.TripID, item.trip
	}
	env, size, err := client.request(ctx, http.MethodGet, path, nil)
	if err == nil {
		expectedJSON, _ := json.Marshal(expected)
		if !jsonEqual(env.Data, expectedJSON) {
			err = fmt.Errorf("%s read mismatch", name)
		}
	}
	return operationResult{name: name, httpRequests: 1, responseBytes: size, err: err}
}

func invokeUpdateRead(ctx context.Context, client *apiClient, item *record, rng *mathrand.Rand) operationResult {
	item.mu.Lock()
	defer item.mu.Unlock()
	kind := rng.Intn(6)
	version := rng.Uint64()
	var method, path, name string
	var body any
	switch kind {
	case 0:
		item.config.Value = fmt.Sprintf("v-%016x", version)
		item.config.Description = fmt.Sprintf("d-%016x", rng.Uint64())
		method, path, name, body = http.MethodPut, "/api/v1/configservice/configs", "update_read_config", item.config
	case 1:
		item.station.Name = fmt.Sprintf("Station-%016x", version)
		item.station.StayTime = 1 + int(version%120)
		method, path, name, body = http.MethodPut, "/api/v1/stationservice/stations", "update_read_station", item.station
	case 2:
		item.train.AverageSpeed = 80 + int(version%420)
		item.train.EconomyClass = 100 + int((version>>8)%900)
		method, path, name, body = http.MethodPut, "/api/v1/trainservice/trains", "update_read_train", item.train
	case 3:
		item.route.Distances[1] = 100 + int(version%1800)
		item.routeIn.DistanceList = fmt.Sprintf("0,%d", item.route.Distances[1])
		method, path, name, body = http.MethodPost, "/api/v1/routeservice/routes", "update_read_route", item.routeIn
	case 4:
		item.price.BasicPriceRate = 0.1 + float64(version%8000)/10000
		item.price.FirstClassPriceRate = 0.9 + float64((version>>8)%10000)/10000
		method, path, name, body = http.MethodPut, "/api/v1/priceservice/prices", "update_read_price", item.price
	default:
		item.tripIn.EndTime = item.tripIn.StartingTime + int64(time.Minute/time.Millisecond)*int64(60+version%600)
		item.trip.EndTime = item.tripIn.EndTime
		method, path, name, body = http.MethodPut, "/api/v1/travelservice/trips", "update_read_trip", item.tripIn
	}
	_, firstSize, err := client.request(ctx, method, path, body)
	if err != nil {
		return operationResult{name: name, httpRequests: 1, responseBytes: firstSize, err: err}
	}
	read := readLocked(ctx, client, item, kind)
	read.name = name
	read.httpRequests++
	read.responseBytes += firstSize
	return read
}

func invokeEphemeralConfig(ctx context.Context, client *apiClient, rng *mathrand.Rand, counter uint64, scheduled time.Time) operationResult {
	token := fmt.Sprintf("ephemeral-%d-%016x-%d", os.Getpid(), rng.Uint64(), counter)
	item := configEntity{Name: token, Value: strconv.FormatInt(scheduled.UnixNano(), 10), Description: token + "-description"}
	_, createSize, err := client.request(ctx, http.MethodPost, "/api/v1/configservice/configs", item)
	if err != nil {
		return operationResult{name: "create_read_delete_config", httpRequests: 1, responseBytes: createSize, err: err}
	}
	env, readSize, err := client.request(ctx, http.MethodGet, "/api/v1/configservice/configs/"+url.PathEscape(item.Name), nil)
	if err == nil {
		expected, _ := json.Marshal(item)
		if !jsonEqual(env.Data, expected) {
			err = errors.New("ephemeral config read-your-write mismatch")
		}
	}
	_, deleteSize, deleteErr := client.request(ctx, http.MethodDelete, "/api/v1/configservice/configs/"+url.PathEscape(item.Name), nil)
	if err == nil {
		err = deleteErr
	}
	return operationResult{name: "create_read_delete_config", httpRequests: 3, responseBytes: createSize + readSize + deleteSize, err: err}
}

func jsonEqual(left, right []byte) bool {
	var a any
	var b any
	return json.Unmarshal(left, &a) == nil && json.Unmarshal(right, &b) == nil && reflect.DeepEqual(a, b)
}

func classifyError(err error) string {
	text := err.Error()
	if errors.Is(err, context.DeadlineExceeded) || strings.Contains(text, "Client.Timeout") {
		return "timeout"
	}
	if strings.Contains(text, "mismatch") {
		return "read_your_write"
	}
	if strings.Contains(text, "HTTP") || strings.Contains(text, "application status") {
		return "application"
	}
	return "transport_or_decode"
}

func summarize(values []float64) percentileSummary {
	if len(values) == 0 {
		return percentileSummary{}
	}
	sort.Float64s(values)
	var sum float64
	for _, value := range values {
		sum += value
	}
	return percentileSummary{
		Mean: sum / float64(len(values)),
		P50:  percentile(values, 0.50),
		P95:  percentile(values, 0.95),
		P99:  percentile(values, 0.99),
		Max:  values[len(values)-1],
	}
}

func percentile(values []float64, quantile float64) float64 {
	if len(values) == 1 {
		return values[0]
	}
	position := quantile * float64(len(values)-1)
	lower := int(math.Floor(position))
	upper := int(math.Ceil(position))
	if lower == upper {
		return values[lower]
	}
	weight := position - float64(lower)
	return values[lower]*(1-weight) + values[upper]*weight
}
