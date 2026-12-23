# ai-gateway

Satu endpoint untuk klien OpenAI Chat, Anthropic Messages dan OpenAI Responses,
diteruskan ke provider OpenAI-compatible, Anthropic-compatible atau Antigravity.
Satu binary Go dengan dashboard tertanam. Rencana lengkap: [PLAN.md](PLAN.md).

## Menjalankan

### Docker

```bash
GATEWAY_SECRET=$(openssl rand -hex 32) docker compose up -d --build
```

Simpan `GATEWAY_SECRET`: tanpa itu kunci upstream yang tersimpan tidak bisa dibuka.

### Dari source

```bash
(cd web && npm ci && npm run build)
go build -o bin/gateway ./cmd/gateway
./bin/gateway
```

Saat pertama jalan, password admin acak dicetak **sekali** di stderr
(`docker compose logs gateway`). Dashboard: <http://localhost:20128>.
Lupa password: `gateway reset-password admin`.

## Langkah awal
1. **Providers** → tambah provider (kind, prefix, base URL) → tambah koneksi (API key) → Sinkron model.
2. **Combos & Aliases** (opsional).
3. **Endpoint & Keys** → buat key, lalu pakai sebagai `Authorization: Bearer` atau `x-api-key`.

Nama model yang diterima: alias, nama combo, atau `prefix/model`.

## Konfigurasi

| Variabel | Default | Keterangan |
|---|---|---|
| `GATEWAY_ADDR` | `:20128` | alamat listen |
| `GATEWAY_DATA_DIR` | `./data` | lokasi SQLite |
| `GATEWAY_SECRET` | dibuat di `data/secret.key` | wajib (≥ 32) bila production |
| `GATEWAY_ENV` | | `production` |
| `GATEWAY_TRUSTED_PROXIES` | | IP/CIDR proxy yang dipercaya untuk `X-Forwarded-*` |
| `GATEWAY_ALLOW_LOCAL_UPSTREAM` | | `1` untuk upstream localhost/LAN (mis. Ollama) |
| `GATEWAY_ADMIN_TOKEN` | | bearer token (≥ 16) untuk otomasi admin API |
| `GATEWAY_ANTIGRAVITY_CLIENT_ID` / `_CLIENT_SECRET` | | OAuth client Antigravity, disediakan sendiri |
| `GATEWAY_ANTIGRAVITY_USER_AGENT` | `antigravity` | |
| `GATEWAY_LOG_LEVEL` | `info` | |
| `GATEWAY_KEY_MAX_CONCURRENT` | `0` | request paralel per API key (0 = bebas) |
| `GATEWAY_KEY_RATE_PER_MINUTE` | `0` | request per menit per API key (0 = bebas) |
| `GATEWAY_CONFIG` | | file `GATEWAY_NAMA=nilai`; env tetap menang |

Kontrak admin API: [api/openapi.yaml](api/openapi.yaml).

## Antigravity
API tidak resmi: bisa berubah atau diblokir, dan pemakaiannya lewat gateway bisa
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
go run ./scripts/loadtest      # overhead & memori, butuh bin/gateway
cd web && npm run dev          # proxy ke :20128
cd web && npm run gen          # tipe dari openapi.yaml
```
