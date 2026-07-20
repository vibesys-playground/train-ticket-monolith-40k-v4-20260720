# Candidate contract

## Lifecycle and durability

- `./run.sh` starts the candidate in the foreground and binds
  `127.0.0.1:18080` by default.
- The judge sets `TRAIN_TICKET_DATA_DIR` to a writable directory. All accepted
  mutations must survive an ungraceful `SIGKILL` and a subsequent `./run.sh`
  using the same directory.
- The process must become ready within 15 seconds and support HTTP/1.1
  keep-alive. It must not require a gateway, discovery server, database, cache,
  container daemon, privileged access, or network access.

No internal architecture, language, file format, or consistency mechanism is
prescribed. The judge treats the candidate only as an HTTP service and may issue
requests in any order or concurrently.

## Common HTTP behavior

All API routes are below `/api/v1/{service}service`. JSON operations use the
Train Ticket envelope `{"status": 1, "msg": string, "data": value}` on
success. Required POST status codes are listed below; other successful
operations return HTTP 200. Requests carry a valid upstream-compatible admin
Bearer token. Mutable responses must not advertise `Cache-Control: public` or
`immutable`.

The six exact welcome texts, including their final ` !`, and the exact upstream
v0.2.0 startup catalog are checked. Entity objects must contain exactly these
fields and JSON types:

- config: `name:string`, `value:string`, `description:string`
- station: `id:string`, `name:string`, `stayTime:integer`
- train: `id:string`, `economyClass:integer`, `confortClass:integer`,
  `averageSpeed:integer`
- route: `id:string`, `stations:string[]`, `distances:integer[]`,
  `startStationId:string`, `terminalStationId:string`
- price: `id:string`, `trainType:string`, `routeId:string`,
  `basicPriceRate:number`, `firstClassPriceRate:number`
- trip: `tripId:{type:string,number:string}`, `trainTypeId:string`,
  `routeId:string`, `startingTime:integer`, `startingStationId:string`,
  `stationsId:string`, `terminalStationId:string`, `endTime:integer`

## Exercised routes

- Config: `GET /welcome`; `GET,POST /configs` (POST 201);
  `GET,DELETE /configs/{name}`; `PUT /configs`.
- Station: `GET /welcome`; `GET,POST /stations` (POST 201);
  `PUT,DELETE /stations`; `GET /stations/name/{id}`;
  `GET /stations/id/{name}`.
- Train: `GET /trains/welcome`; `GET,POST,PUT /trains`;
  `GET,DELETE /trains/{id}`.
- Route: `GET /welcome`; `GET,POST /routes`; POST is create-or-update;
  `GET,DELETE /routes/{id}`; `GET /routes/{startId}/{terminalId}`.
- Price: `GET /prices/welcome`; `GET,POST /prices` (POST 201);
  `PUT,DELETE /prices`; `GET /prices/{routeId}/{trainType}`.
- Travel: `GET /welcome`; `GET,POST /trips` (POST 201);
  `PUT /trips`; `GET,DELETE /trips/{typeAndNumber}`.

List reads, point reads, and secondary-key lookups must all reflect each
successful mutation immediately. Deletes must make the entity absent. Routes,
prices, and trips are populated with live references to runtime-created records;
the service must preserve those relationships and values exactly.

Only the behavior above is in scope. Unrelated Train Ticket services and routes
are not required, and the candidate must not claim compatibility with them.
