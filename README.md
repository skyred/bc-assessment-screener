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

Optional Places enrichment: set `GOOGLE_PLACES_API_KEY` to look up flagged Class 5, Class 6, and split-class rows with Places API (New) Text Search. Unset or empty skips enrichment and leaves `Business Name`, `Business Type`, `Phone`, and `Website` blank. `PLACES_LIMIT` / `--places-limit` defaults to `500` live calls (`0` disables calls); cache hits are free. Results cache by PID in Google Sheets `_places_cache` (kept across `--full-rerun`) and optionally in `PLACES_CACHE_FILE` / `--places-cache` (for example `.places-cache.json`) so dry-run CSV exports can resume without Sheets.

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
go run ./cmd/screener --dry-run --csv ./testdata/property-tax-report-sample.csv --no-history
go run ./cmd/screener --dry-run --export-csv /tmp/flagged-2026-places.csv --places-cache .places-cache.json --places-limit 500
```

`--full-rerun` / `FULL_RERUN=true` clears results and checkpoint, then screens from the start. `--dry-run` prints summary stats and sample rows and does not touch Google Sheets. `--with-parcels` / `ENABLE_PARCEL_JOIN=true` joins parcel polygons for lot sq ft and `$/lot sq ft` equity gaps. `--export-csv` writes the Flagged Properties header and rows locally during dry-run or Sheets runs. `--no-history` / `ENABLE_HISTORY=false` skips the 2024–2025 PID join. `--places-limit` caps live Places lookups; `--places-cache` resumes enrichment from a local PID cache.
