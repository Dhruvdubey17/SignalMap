# SignalMap

[![CI](https://github.com/Dhruvdubey17/SignalMap/actions/workflows/ci.yml/badge.svg)](https://github.com/Dhruvdubey17/SignalMap/actions/workflows/ci.yml)

Open the app and see which corner of which floor on campus has the fastest Wi-Fi right now, measured by other students' phones minutes ago.

SignalMap is a live map of Northeastern's campus. Students run a speed test from the app, the server times it, places it in a building, floor and 25 m cell with PostGIS, throws out fakes and outliers, and pushes the updated spot to every open map over a WebSocket.

<p>
  <img src="docs/map-first-readings.webp" width="300" alt="The map on the first day: Snell Library filled in with a 175 Mbps tag on floor 4, and the floor list on the right">
  <img src="docs/map-dark.webp" width="300" alt="The map in dark mode with tags on Snell Library, Snell Engineering Center and Curry Student Center, and the fastest spots listed below">
</p>

React Native (Expo), TypeScript, Go, PostgreSQL with PostGIS.

## How it works

```
phone:  POST /v1/tests -> 5 pings -> 10 MB download -> SHA-256 proof -> 5 MB upload -> POST /v1/readings
server: speedtest (times everything) -> reading (boundary checks) -> ingest (PostGIS: building, floor,
        cell; travel and rate checks; outlier flags) -> spots (one device, one vote medians) -> live (WebSocket)
```

- The phone never sends a speed. The server records when pings arrive, when the first byte of the download leaves, when the hash of those bytes comes back, and how long the upload body takes. A typed-in number has nowhere to go.
- A token makes one reading. Readings are rejected for being off campus, off campus Wi-Fi, on a floor the building doesn't have, more than 30 m/s from the same phone's last reading, or past 20 an hour.
- Accepted readings that look wrong next to their spot's other readings are flagged by a modified z-score and left out of the medians, but kept.
- Each spot's numbers are medians over devices, so one phone testing 20 times counts once. Every spot carries the time of its last reading, and the app labels it fresh (under an hour), recent (under a day) or old (under 14 days).

## Results

### Real readings on campus

From `results/campus.json`, written by `make campus-results` from the production database.

| | |
|---|---|
| Readings | 10, all accepted, 0 flagged as outliers |
| Devices | 1 (an iPhone) |
| Where | 5 buildings, 6 building floors, 9 spots; 6 readings indoors and 4 outdoors |
| When | December 9, 2026 |
| Download | median 154.9 Mbps (27.4 to 288.9) |
| Upload | median 226.7 Mbps (83.0 to 262.7) |
| Latency | median 25.0 ms (22.4 to 101.2) |

All 10 came from one phone, so "one device, one vote" and the device counts haven't been exercised on real data yet. The 4 outdoor readings were taken inside buildings; GPS indoors put them past the wall. Fixes within their accuracy of a wall (up to 30 m) now count as inside, a change made after these readings.

### Synthetic: fake readings caught

From `results/filter.json`. These numbers come from `make simulate`, which plays made-up phones against a local server. They test the pipeline, not Northeastern's Wi-Fi.

150 honest simulated devices ran 10 tests each at 60 spots, with injected bad readings mixed in (seed 1).

| Injected | Readings | Caught |
|---|---|---|
| Off campus (2 km away) | 40 | 40 rejected `off_campus` |
| Replayed token | 40 | 40 rejected `token_used` |
| Wrong download hash | 40 | 40 rejected `test_incomplete` |
| Spammer past 20 an hour | 40 | 40 rejected |
| Teleporting 500 m in 5 s | 20 | 20 rejected `impossible_travel` |
| Floor 25 of a short building | 30 | 30 rejected `bad_floor` |
| Noise (a twentieth of the true speed) | 79 | 79 flagged as outliers |

That's 289 of 289 bad readings caught. Of 1,421 honest readings, 0 were rejected and 19 (1.3%) were wrongly flagged.

Spot error against the simulated truth, for the 60 spots with at least 3 devices:

| | SignalMap spot medians | Plain mean of every reading |
|---|---|---|
| Download, median error | 5.5% | 4.2% |
| Download, p90 error | 11.0% | 10.0% |
| Upload, median error | 4.8% | 4.1% |
| Upload, p90 error | 9.8% | 10.2% |
| Latency, median error | 4.7% | 6.1% |
| Latency, p90 error | 13.7% | 13.4% |

The medians are less accurate than a plain mean for download. In this simulation no honest device repeats a spot often enough for one device, one vote to matter, and a median of about 25 readings is noisier than their mean. The medians are kept because a mean moves with every fake that gets past the checks, and one phone testing 20 times would pull it.

### Synthetic: reading to map

From `results/latency.json`, same simulated run. The server, database and simulator all ran on one Apple M3 Mac, with the download cut to 1 MB and the upload to 0.5 MB so the run took minutes.

- 50 WebSocket subscribers stayed connected for the whole run; none were dropped.
- From just before `POST /v1/readings` to the spot arriving at a subscriber: p50 4.2 ms, p95 6.4 ms, p99 15.3 ms, over 77,000 reading and subscriber pairs.
- 1,540 accepted readings at 3.6 a second.

## Run it

Needs Go 1.27, Node 22, Docker, and an iPhone with Expo Go.

```
make db                 build and start the PostGIS container on port 5433
make campus             fetch the campus outline and buildings from OpenStreetMap and load them
make server             serve the API on :8080
make check              format, lint, types and unit tests (what CI runs)
make test-integration   the database tests, against the container
make simulate           synthetic phones against a running server, writes results/filter.json and latency.json
cd mobile && npx expo start
```

The app talks to the hosted server unless `EXPO_PUBLIC_SIGNALMAP_URL` points it elsewhere.

The server reads:

| Variable | Meaning |
|---|---|
| `SIGNALMAP_DATABASE_URL` | Postgres with PostGIS (required) |
| `SIGNALMAP_ADDR` | listen address, default `:8080` |
| `SIGNALMAP_DOWNLOAD_BYTES`, `SIGNALMAP_UPLOAD_BYTES` | test sizes, default 10 MB and 5 MB |
| `SIGNALMAP_WIFI_CIDRS` | campus Wi-Fi ranges; empty turns the check off |
| `SIGNALMAP_CLIENT_IP_HEADER` | the header a proxy puts the caller's address in; empty uses the connection |

In production the server runs on Railway from `server/Dockerfile`, with `SIGNALMAP_WIFI_CIDRS=129.10.0.0/16,155.33.0.0/16` (Northeastern's two ARIN blocks) and `SIGNALMAP_CLIENT_IP_HEADER=X-Real-IP`, which Railway's edge sets on every request. The database is on Neon.

## Design decisions

- The server times the test. Trusting the phone's own numbers was rejected, since any app can send any number. The cost: the download clock stops when the hash arrives, so a slow phone hashing 10 MB reads a little low. It can only read low.
- Readings group by building, floor and a 25 m cell in UTM zone 19N. Raw points were rejected for privacy and because indoor GPS is too rough to mean anything finer.
- A fix that sent a floor and lands within its accuracy of a building's wall, up to 30 m, counts as inside that building. Without it, 4 of the first 10 real readings lost their floor. The cap stops a rough fix from claiming a building across the street.
- Outliers use a modified z-score on the logs of download, upload and latency (Iglewicz and Hoaglin). A mean and standard deviation were rejected because one fake moves both. Flagged readings stay in the table and are rechecked as data arrives.
- Spot values are medians of each device's median. A plain mean was rejected despite measuring slightly better in simulation (see Results), because it lets one device drag a spot.
- Campus Wi-Fi is checked on the server, by the caller's IP address against Northeastern's ranges, so the phone has no say in it.
- Live updates go through a hub in one server process. Postgres `LISTEN/NOTIFY` was rejected until there's more than one instance.
- Building outlines come from the OpenStreetMap API and Nominatim. Overpass was rejected after its main server and two mirrors answered 502 on the day the data was fetched.
- The map is Apple Maps through `react-native-maps`, which needs no API key on iOS. The look is a plan drawing: tested buildings filled solid, untested ones dashed, tags shaded by speed.

## Data sources and credits

- Building outlines, names and floor counts: © OpenStreetMap contributors, under the ODbL. 72 of the 120 campus buildings have no floor count in OpenStreetMap.
- Campus outline: OpenStreetMap relation 3905196 through Nominatim.
- Campus Wi-Fi ranges: ARIN's records for Northeastern University.
- Outlier method: B. Iglewicz and D. Hoaglin, *How to Detect and Handle Outliers*, 1993.

## Privacy

The exact position is never stored: the server keeps only the building, floor and 25 m cell. The device id is a random UUID the phone makes up, with no account behind it. The app asks for location only when you run a test, and sends it only with that test. Your IP address is checked against the campus ranges and then dropped; SignalMap doesn't store or log it.

## Limitations

- Wi-Fi signal strength comes from Android phones only, since iOS gives apps no signal value. Every real reading so far is from an iPhone, so no real signal data exists yet.
- Indoor GPS is rough. Cells are 25 m, and the floor is whatever the student picks.
- A device id is a random number, so a determined faker can rotate it. Server timing still means they can't type in a speed, and the campus, Wi-Fi, travel and rate checks still apply.
- Speed is measured to the SignalMap server on Railway, not to every site on the internet.
- The synthetic results test the pipeline on made-up phones and say nothing about Northeastern's real Wi-Fi.
- Live updates run in one server process.
- Building outlines come from OpenStreetMap and can be missing or out of date.
- Tested on iOS only.

## License

MIT. See `LICENSE`.
