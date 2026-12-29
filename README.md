# bc-assessment-screener

Deterministic BC property-assessment appeal screener. Configure env vars, then run the CLI.

## Configure

```bash
cp .env.example .env
```

Required unless `--dry-run`:

- `GOOGLE_SHEET_ID`
- Google credentials, either:
  - `GOOGLE_SERVICE_ACCOUNT_JSON` — file path, raw JSON, or base64 JSON
  - or `GOOGLE_CLIENT_ID`, `GOOGLE_CLIENT_SECRET`, and `GOOGLE_REFRESH_TOKEN`

Share the spreadsheet with the service-account email (Editor). Optional: `REPORT_YEAR` (default `2026`), `TAX_YEAR` (default `2027`), `CSV_PATH`, mill rates, Additional School Tax rates, `BATCH_SIZE`, `ENABLE_PARCEL_JOIN`.

Filters (defaults): `NEW_CONSTRUCTION_FILTER=exclude` (`tag` keeps and labels rows, `off` disables), `MIN_EST_SAVINGS=500`, `MIN_ASSESSED_VALUE=50000` (`0` disables either floor). History join is on by default (`ENABLE_HISTORY=true`).

Business enrichment fills `Business Name`, `Business Type`, `Phone`, `Website`, and `Source` for flagged Class 5, Class 6, and split-class rows, highest Year-1 savings first. OpenStreetMap is the default no-key path (`ENABLE_OSM=true`): Nominatim geocodes the Vancouver address, then Overpass picks a nearby named `shop`/`office`/`amenity`/`craft` POI. Set `GOOGLE_PLACES_API_KEY` to try Places API (New) first and fall back to OSM on a miss. `OSM_LIMIT` / `--osm-limit` defaults to `50` live OSM lookups and `PLACES_LIMIT` / `--places-limit` defaults to `500` live Google calls (`0` disables either); cache hits are free. Disable OSM with `ENABLE_OSM=false` or `--no-osm`. Identify OSM traffic with `OSM_USER_AGENT` or `OSM_CONTACT_EMAIL`; override endpoints with `NOMINATIM_URL` / `OVERPASS_URL`. Results cache by PID in Google Sheets `_places_cache` (kept across `--full-rerun`) and optionally in `PLACES_CACHE_FILE` / `--places-cache` (for example `.places-cache.json`) so dry-run CSV exports can resume without Sheets. Public Nominatim allows at most 1 request/second; keep live limits modest and reuse the PID cache.

## Run

```bash
go run ./cmd/screener
```

Resumable: rerunning continues from the `_checkpoint` tab and skips folios already on `Flagged Properties`.

```bash
go run ./cmd/screener --full-rerun
go run ./cmd/screener --dry-run
go run ./cmd/screener --with-parcels
go run ./cmd/screener --no-history
go run ./cmd/screener --dry-run --export-csv /tmp/flagged-2026.csv
go run ./cmd/screener --dry-run --csv ./testdata/property-tax-report-sample.csv --no-history --no-osm
go run ./cmd/screener --dry-run --osm-limit 20 --export-csv /tmp/flagged-osm.csv --places-cache .places-cache.json
go run ./cmd/screener --dry-run --export-csv /tmp/flagged-2026-places.csv --places-cache .places-cache.json --places-limit 500
```

`--full-rerun` / `FULL_RERUN=true` clears results and checkpoint, then screens from the start. `--dry-run` prints summary stats and sample rows and does not touch Google Sheets. `--with-parcels` / `ENABLE_PARCEL_JOIN=true` joins parcel polygons for lot sq ft and `$/lot sq ft` equity gaps. `--export-csv` writes the Flagged Properties header and rows locally during dry-run or Sheets runs. `--no-history` / `ENABLE_HISTORY=false` skips the 2024–2025 PID join. `--osm-limit` caps live OSM lookups; `--places-limit` caps live Places lookups; `--places-cache` resumes enrichment from a local PID cache. `--no-osm` skips OpenStreetMap enrichment.
