<p><img src="docs/dwara_brand_assets/dwara-logo.svg" alt="dwara — One gateway to every intelligence." width="420"></p>

# dwara

*One gateway to every intelligence.* AI gateway & proxy; identitas dan aturan desain: [panduan brand](docs/panduan_desain_brand_dwara_agent_harness_guide.md).

Satu endpoint untuk klien OpenAI Chat, Anthropic Messages dan OpenAI Responses,
diteruskan ke provider OpenAI-compatible, Anthropic-compatible atau Antigravity.
Satu binary Go dengan dashboard tertanam. Rencana lengkap: [PLAN.md](PLAN.md).

## Menjalankan

### Docker

```bash
DWARA_SECRET=$(openssl rand -hex 32) docker compose up -d --build
```

Simpan `DWARA_SECRET`: tanpa itu kunci upstream yang tersimpan tidak bisa dibuka.

### Dari source

```bash
(cd web && npm ci && npm run build)
go build -o bin/dwara ./cmd/dwara
./bin/dwara
```

Saat pertama jalan, password admin acak dicetak **sekali** di stderr
(`docker compose logs dwara`). Dashboard: <http://localhost:20128>.
Lupa password: `dwara reset-password admin`.

## Langkah awal
1. **Providers** → tambah provider (kind, prefix, base URL) → tambah koneksi (API key) → Sinkron model.
2. **Combos & Aliases** (opsional).
3. **Endpoint & Keys** → buat key, lalu pakai sebagai `Authorization: Bearer` atau `x-api-key`.

Nama model yang diterima: alias, nama combo, atau `prefix/model`.

## Konfigurasi

| Variabel | Default | Keterangan |
|---|---|---|
| `DWARA_ADDR` | `:20128` | alamat listen |
| `DWARA_DATA_DIR` | `./data` | lokasi SQLite |
| `DWARA_SECRET` | dibuat di `data/secret.key` | wajib (≥ 32) bila production |
| `DWARA_ENV` | | `production` |
| `DWARA_TRUSTED_PROXIES` | | IP/CIDR proxy yang dipercaya untuk `X-Forwarded-*` |
| `DWARA_ALLOW_LOCAL_UPSTREAM` | | `1` untuk upstream localhost/LAN (mis. Ollama) |
| `DWARA_ADMIN_TOKEN` | | bearer token (≥ 16) untuk otomasi admin API |
| `DWARA_ANTIGRAVITY_CLIENT_ID` / `_CLIENT_SECRET` | | OAuth client Antigravity, disediakan sendiri |
| `DWARA_ANTIGRAVITY_USER_AGENT` | `antigravity` | |
| `DWARA_LOG_LEVEL` | `info` | |
| `DWARA_KEY_MAX_CONCURRENT` | `0` | request paralel per API key (0 = bebas) |
| `DWARA_KEY_RATE_PER_MINUTE` | `0` | request per menit per API key (0 = bebas) |
| `DWARA_CONFIG` | | file `DWARA_NAMA=nilai`; env tetap menang |

Kontrak admin API: [api/openapi.yaml](api/openapi.yaml).

## Antigravity
API tidak resmi: bisa berubah atau diblokir, dan pemakaiannya lewat dwara bisa
melanggar ketentuan layanan Google (akun bisa kena tindakan). Periksa dulu.
Gateway ini tidak menyamar atau menyiasati deteksi (tanpa tool umpan, tanpa
penulisan ulang prompt).

## Batasan
- Responses API stateless (`previous_response_id` ditolak).
- Saat diterjemahkan antar-format, server tool (mis. web search) dan field khusus vendor tidak ikut.
- Detail request disimpan hanya untuk key yang mengaktifkannya (maks 1 MiB, gzip).

## Pengembangan

```bash
go test -race ./...
go run ./scripts/loadtest      # overhead & memori, butuh bin/dwara
cd web && npm run dev          # proxy ke :20128
cd web && npm run gen          # tipe dari openapi.yaml
```
