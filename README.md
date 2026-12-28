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

## Run

```bash
go run ./cmd/screener
```

Resumable: rerunning continues from the `_checkpoint` tab and skips folios already on `Flagged Properties`.

```bash
go run ./cmd/screener --full-rerun
go run ./cmd/screener --dry-run
go run ./cmd/screener --with-parcels
go run ./cmd/screener --dry-run --csv ./testdata/property-tax-report-sample.csv
```

`--full-rerun` / `FULL_RERUN=true` clears results and checkpoint, then screens from the start. `--dry-run` prints summary stats and sample rows and does not touch Google Sheets. `--with-parcels` / `ENABLE_PARCEL_JOIN=true` joins parcel polygons for lot sq ft and `$/lot sq ft` equity gaps.
