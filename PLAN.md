# ai-gateway — Rencana Pembuatan

Rewrite dari nol dari 9Router (`/Works/Development/self-project/9router`), dengan hanya fitur yang dipakai.
Backend **Go**, frontend **TypeScript (Vite + React)**, dashboard di-embed ke satu binary.

Status: **Fase 0–7 diimplementasikan** (2026-12-23), diuji dengan upstream palsu; belum diuji dengan provider, klien, atau akun nyata.

Penyimpangan dari rencana: detail request dikompres gzip (bukan zstd); grafik dibuat sendiri (tanpa Recharts/uPlot); OAuth Antigravity selesai dengan menempel URL redirect (`/exchange`, bukan `/callback`); error 400/404/413/422 dari upstream tidak membuat akun cooldown; fixture memakai upstream palsu di dalam test, bukan rekaman nyata di `testdata/`.

---

## 1. Tujuan dan non-tujuan

### Tujuan
- Satu endpoint yang kompatibel dengan tiga format klien: **OpenAI Chat**, **Anthropic Messages**, **OpenAI Responses**.
- Upstream: provider **OpenAI-compatible** (API key), **Anthropic-compatible** (API key), dan **Antigravity** (OAuth Google).
- Combo model (fallback / round-robin), fallback antar-akun dengan cooldown, alias model.
- Multi-user dengan role, API key dengan batasan model.
- Pencatatan usage, retention, tracker kuota.
- Dashboard ringan (7 halaman inti).
- Satu binary, memori idle target **< 50 MB**.

### Non-tujuan (sengaja dibuang dari 9Router)
Kiro, Codex, Claude OAuth, Cursor, provider OAuth lain, tunnel Cloudflare/Tailscale, MITM, cloud sync, PXPIPE/RTK/Caveman, translator playground, media (audio/video/image), i18n, CLI launcher/tray, migrasi data lama.

### Metrik sukses
| Metrik | Target |
|---|---|
| RSS idle | < 50 MB |
| Overhead latensi proxy (pass-through) | < 5 ms p95 |
| Time-to-first-byte streaming | tidak menambah buffering (flush per event) |
| Ukuran binary | < 40 MB (termasuk dashboard) |
| Cakupan test kontrak translator | semua pasangan format × (stream, non-stream, tool call, thinking) |

---

## 2. Arsitektur

```
Klien (OpenAI / Claude Code / Codex)
        │
        ▼
 ┌───────────────┐   auth (API key) → policy model → rate guard
 │ gateway (HTTP)│
 └──────┬────────┘
        ▼
 ┌───────────────┐   resolve: alias → combo → daftar target (provider/model)
 │ router        │   pilih akun: prioritas / round-robin / cooldown / model lock
 └──────┬────────┘
        ▼
 ┌───────────────┐   format klien → format upstream  (via format kanonik)
 │ translate     │   pass-through bila format sama
 └──────┬────────┘
        ▼
 ┌───────────────┐   HTTP upstream, refresh token, retry, stream
 │ provider      │   openai-compat | anthropic-compat | antigravity
 └──────┬────────┘
        ▼
  stream balik → translate balik → klien;  usage dicatat async
```

### Keputusan desain kunci
1. **Format kanonik internal, bukan "pivot lewat OpenAI".** 9Router memakai OpenAI sebagai perantara sehingga info Claude (thinking, cache_control, block) hilang di hop pertama. Di sini ada tipe internal `canon.Request/Event` yang cukup kaya; setiap format punya `decode` (ke kanonik) dan `encode` (dari kanonik).
2. **Pass-through bila format klien = format upstream.** Kasus paling umum (OpenAI→OpenAI-compat, Claude→Anthropic-compat) tidak boleh di-parse penuh: hanya baca `model`, `stream`, lalu teruskan byte. Ini menjaga memori dan field vendor tidak hilang.
3. **Field tak dikenal dipertahankan** memakai `json.RawMessage` / `map[string]json.RawMessage` untuk bagian bebas (tool schema, field vendor).
4. **Streaming event demi event.** Tidak pernah menampung seluruh respons. Satu `io.Pipe`/channel kecil per request; `http.Flusher` setiap event.
5. **Satu SQLite** (`modernc.org/sqlite`, tanpa CGO), WAL mode, writer tunggal untuk usage lewat channel batching.
6. **Config-driven**: aturan error → cooldown, daftar model, header vendor ada di data/konstanta, bukan tersebar di kode.

### Struktur repo
```
ai-gateway/
  cmd/gateway/main.go
  internal/
    config/            env + file config, default aman
    gateway/           handler /v1/*, middleware, SSE writer
    canon/             tipe kanonik (Request, Message, Block, Event, Usage)
    format/
      openai/          decode/encode Chat Completions (+stream)
      anthropic/       decode/encode Messages (+stream)
      responses/       decode/encode Responses API (+stream)
      gemini/          format internal Antigravity (generateContent)
    provider/
      openai/          upstream OpenAI-compatible
      anthropic/       upstream Anthropic-compatible
      antigravity/     upstream + OAuth Google + kuota
    router/            alias, combo, pemilihan akun, cooldown, backoff
    auth/              API key, user, role, sesi dashboard, login limiter
    store/             SQLite, migrasi, repo per entitas
    usage/             pencatat async, agregasi, retention
    admin/             API admin (REST) untuk dashboard
    obs/               logger, ring buffer console log, metrik
  api/openapi.yaml     kontrak admin API (sumber tipe FE)
  web/                 Vite + React + TS, build → web/dist (go:embed)
  testdata/            fixture request/response nyata per vendor
  scripts/             bench memori, gen tipe, seed
```

---

## 3. Model data (SQLite)

```sql
users(id, username UNIQUE, password_hash, role CHECK(role IN ('admin','viewer')),
      is_active, created_at, updated_at)

sessions(id, user_id, token_hash, expires_at, created_at, ip, ua)

api_keys(id, user_id, name, key_prefix, key_hash UNIQUE, is_active,
         created_at, last_used_at, expires_at NULL)
api_key_models(api_key_id, model_pattern)      -- kosong = semua model

providers(id, kind CHECK(kind IN ('openai','anthropic','antigravity')),
          name, prefix UNIQUE, base_url, headers_json, is_active, created_at)

connections(id, provider_id, name, auth_type CHECK(auth_type IN ('apikey','oauth')),
            secret_enc BLOB,            -- API key / token, dienkripsi (AES-GCM)
            priority, is_active,
            backoff_level, cooldown_until, last_error, last_error_at,
            extra_json, created_at, updated_at)
connection_model_locks(connection_id, model, locked_until)

models(id, provider_id, model_id, display_name, ctx_len, caps_json, is_custom)
aliases(alias PRIMARY KEY, target)               -- "alias" → "prefix/model"

combos(id, name UNIQUE, strategy CHECK(strategy IN ('fallback','round-robin')),
       sticky_limit, created_at)
combo_models(combo_id, position, target)         -- target = "prefix/model" atau alias

settings(key PRIMARY KEY, value_json)

usage_events(id, ts, api_key_id, user_id, provider_id, connection_id,
             model, endpoint, client_format, status, latency_ms, ttfb_ms,
             in_tokens, out_tokens, cache_read_tokens, cache_write_tokens,
             reasoning_tokens, cost_micros, error_text NULL)
usage_daily(day, api_key_id, provider_id, model, requests, in_tokens, out_tokens, cost_micros)
request_details(usage_id PRIMARY KEY, req_body_zstd, resp_body_zstd)  -- opsional, bisa dimatikan
pricing(model, in_per_mtok_micros, out_per_mtok_micros, cache_read..., cache_write...)

antigravity_quota(connection_id, model_group, remaining_fraction, reset_at, polled_at)
```

Catatan:
- Secret tidak disimpan plaintext; kunci enkripsi dari `GATEWAY_SECRET` (wajib di produksi).
- API key klien disimpan **hash**; hanya prefix yang tampil lagi. (9Router menyimpan key utuh — perbaikan.)
- `request_details` default **mati** dan di-kompres; retention terpisah.

---

## 4. Permukaan API

### Data plane (autentikasi API key)
| Endpoint | Format | Catatan |
|---|---|---|
| `POST /v1/chat/completions` | OpenAI Chat | stream & non-stream |
| `POST /v1/messages` | Anthropic | + `anthropic-version`, `anthropic-beta` diteruskan |
| `POST /v1/messages/count_tokens` | Anthropic | estimasi lokal atau proxy ke upstream |
| `POST /v1/responses` | OpenAI Responses | dipakai Codex CLI; alias `/responses`, `/codex` bila perlu |
| `GET /v1/models` | OpenAI | difilter per batasan model key |
| `POST /v1/embeddings` | OpenAI | pass-through, provider OpenAI-compat |
| `GET /healthz` | — | tanpa auth |

Tambahan: `POST /v1/embeddings` (pass-through ke provider OpenAI-compat saja).

### Control plane (`/api/*`, sesi dashboard, kontrak di `api/openapi.yaml`)
```
auth:        POST /api/auth/login | logout | GET /api/auth/me | POST /api/auth/password
users:       CRUD /api/users                          (admin)
keys:        CRUD /api/keys  (+ allowed models)       (admin: semua; viewer: milik sendiri)
providers:   CRUD /api/providers, POST /api/providers/:id/test
connections: CRUD /api/connections, POST .../test, POST .../reset-cooldown
             OAuth Antigravity: GET /api/oauth/antigravity/start | /callback
models:      GET/POST/DELETE /api/models (custom), POST /api/providers/:id/sync-models
aliases:     CRUD /api/aliases
combos:      CRUD /api/combos
usage:       GET /api/usage/summary | chart | history | detail/:id | by-model | by-key
quota:       GET /api/quota  (Antigravity), POST /api/quota/refresh
logs:        GET /api/logs/stream (SSE)
settings:    GET/PUT /api/settings
pricing:     CRUD /api/pricing
```

### Role
| Aksi | admin | viewer |
|---|---|---|
| Kelola user, provider, connection, combo, alias, settings | ✔ | ✘ |
| Lihat usage | semua | miliknya |
| Buat/cabut API key | semua | miliknya (self-service) |
| Batas model key | bebas | dibatasi *ceiling* yang ditetapkan admin per user |
| Ganti password | ✔ | ✔ (miliknya) |

---

## 5. Router: combo, akun, cooldown

Disalin konsepnya dari `open-sse/services/accountFallback.js` dan `config/errorConfig.js`:

- **Resolusi nama**: `model` → alias → combo → `prefix/model`. Combo berisi daftar target (boleh merujuk alias, tidak boleh merujuk combo lain → hindari loop).
- **Strategi combo**: `fallback` (urut, lanjut saat gagal) dan `round-robin` dengan `sticky_limit` (N request berturut ke target yang sama).
- **Pemilihan koneksi** dalam satu provider: `priority` naik, lewati yang `cooldown_until > now` atau yang dikunci untuk model itu.
- **Klasifikasi error** (tabel aturan, urutan prioritas: teks dulu, lalu status):
  - `rate limit / too many requests / quota exceeded / capacity / overloaded` → backoff eksponensial, base 2 s, maks 5 menit, level maks 15.
  - `no credentials`, `improperly formed request` → cooldown 2 menit; `request not allowed` → 5 detik.
  - 401/403 → coba refresh token (OAuth) lalu ulang sekali; gagal → cooldown panjang + tandai `last_error`.
  - Lainnya → cooldown transien 30 detik.
  - Batas keras cooldown dari header `retry-after` upstream: 30 menit.
- **Model lock**: bila hanya satu model yang kena limit (mis. `kimi-k2.6:free`), kunci per (koneksi, model), bukan seluruh koneksi.
- **Kapan boleh fallback**: hanya **sebelum byte pertama** dikirim ke klien. Setelah stream dimulai, error dikirim sebagai event error, bukan ganti target.
- State cooldown di memori + persisten ke SQLite (restart tidak mereset).

---

## 6. Translator — bagian paling berisiko

### Matriks (klien → upstream)
| Klien \ Upstream | OpenAI-compat | Anthropic-compat | Antigravity (Gemini) |
|---|---|---|---|
| OpenAI Chat | pass-through | translate | translate |
| Anthropic Messages | translate | pass-through | translate |
| Responses | translate | translate | translate |

### Yang harus benar (daftar uji wajib)
- Pesan system/developer, multi-turn, konten multimodal (gambar base64 & URL).
- **Tool call**: definisi tool, `tool_choice`, argumen streaming parsial, tool result, `is_error`, id tool yang stabil lintas format, parallel tool calls.
- **Thinking/reasoning**: Anthropic `thinking` block + `signature`; OpenAI `reasoning_content`/`reasoning_effort`; Responses `reasoning` item; Gemini `thoughtSignature` (perlu penyimpanan sesi agar bisa diputar ulang).
- **Stream**: delta teks, delta tool, usage di event akhir, `stop_reason` ↔ `finish_reason`, event `ping`, error di tengah stream.
- **Usage**: input/output/cache read/cache write/reasoning token dipetakan ke satu struct.
- **Anthropic-specific**: `cache_control`, `anthropic-beta` (mis. konteks 1M lewat marker `[1m]` pada nama model), `count_tokens`.
- **Responses-specific**: `previous_response_id` (putuskan: tidak didukung / stateless), `input` berbentuk string vs array item, `/responses/compact` (opsional).

### Strategi pengujian
- `testdata/<vendor>/<kasus>.{req,resp,stream}.json` dari rekaman nyata (bisa diambil dari `tests/` dan log 9Router lama).
- Golden test: decode → encode → bandingkan; plus **round-trip property test** untuk field penting.
- Test kontrak jalan dengan server upstream palsu (`httptest`), tanpa jaringan.
- Test "live" terpisah (build tag `live`), butuh kredensial, tidak jalan di CI.

---

## 7. Antigravity

Referensi langsung di repo lama (≈1.3k LOC): `open-sse/executors/antigravity.js` (654), `translator/request/antigravity-to-openai.js`, `translator/response/openai-to-antigravity.js`, `src/sse/services/antigravityQuota*.js`, `src/lib/oauth/providers/antigravity.js`.

Yang perlu dibawa:
- OAuth Google (authorization code + refresh), penyimpanan refresh token terenkripsi, refresh proaktif sebelum kedaluwarsa.
- Bentuk body: format `generateContent` dibungkus `request`, pembersihan JSON Schema untuk tool, sanitasi nama fungsi (`[a-zA-Z_][a-zA-Z0-9_.:\-]{0,63}`), daftar field yang ditolak (thinking/reasoning root fields), batas output 64k token.
- Retry transien (high traffic, capacity, timeout, empty response) dengan batas 15 s; `retry-after` dibatasi 10 s.
- **Anti rate-limit multi-akun**: jangan refresh semua akun bersamaan (commit `fix(antigravity): prevent Google anti-abuse rate limits on multi-account refresh`); sebar dengan jitter.
- Tracker kuota: poller periodik per koneksi, simpan fraksi sisa per grup model + waktu reset, tampil di halaman Quota. Opsional: rotasi akun berdasar sisa kuota (`docs/plans/2026-10-08-antigravity-quota-spread-rotation-design.md`).
- `thoughtSignature` disimpan per sesi dan diputar ulang.

Risiko: ini API tidak resmi dan bisa berubah tanpa pemberitahuan; isolasi dalam paket `provider/antigravity` + `format/gemini` agar mudah dibuang atau diperbaiki. **Cek ketentuan layanan Google** sebelum dipakai serius.

---

## 8. Keamanan

- Default aman: tidak ada password awal tetap; saat pertama jalan, **wizard/CLI membuat admin** (atau password acak dicetak sekali). `GATEWAY_SECRET` wajib di mode produksi.
- API key: format `agw-<random 32B base32>`, disimpan hash (SHA-256 + pepper), dibandingkan constant-time.
- **Key hanya lewat header** (`Authorization: Bearer`, `x-api-key`). Tidak menerima `?key=` (kelemahan di 9Router).
- Sesi dashboard: cookie `HttpOnly; SameSite=Lax; Secure` (otomatis bila HTTPS), CSRF token untuk method mutasi.
- Password: argon2id (atau bcrypt cost ≥ 12). Login limiter per IP + per username.
- IP klien: hanya percaya `X-Forwarded-For` dari daftar proxy tepercaya yang dikonfigurasi (`GATEWAY_TRUSTED_PROXIES`).
- Secret upstream dienkripsi AES-256-GCM; tidak pernah ada di log atau respons API (hanya mask).
- Log: redaksi header `authorization`, `x-api-key`, dan body bila `request_details` aktif.
- SSRF: `base_url` provider custom divalidasi (blokir link-local/metadata; opsi izinkan localhost untuk Ollama dsb. lewat setting eksplisit).
- Batas ukuran body request, timeout header/idle, batas koneksi paralel per key (opsional).

---

## 9. Dashboard (web/)

Stack: Vite + React + TypeScript, TanStack Query + TanStack Router, Tailwind, komponen ringan (shadcn/ui bila cocok), grafik pakai Recharts/uPlot. Tipe API dibuat dari `api/openapi.yaml` (`openapi-typescript`).

| Halaman | Isi |
|---|---|
| Login | username/password |
| **Endpoint & Keys** | URL endpoint, daftar key (prefix, terakhir dipakai), buat/cabut, pilih model yang diizinkan, snippet pemakaian (curl, Claude Code, Codex) |
| **Providers** | provider + koneksi, tes koneksi, prioritas, aktif/nonaktif, cooldown & error terakhir, sinkron model, custom model |
| **Combos & Aliases** | editor combo (urut drag), strategi, alias model |
| **Usage** | ringkasan, grafik token/biaya/latensi, riwayat request, detail request (bila aktif), filter per key/model/provider; pricing |
| **Quota** | kuota Antigravity per akun + waktu reset |
| **Users** | kelola user dan role (admin) |
| **Profile** | ganti password, key milik sendiri |
| (opsional) **Logs** | log server live via SSE |

---

## 10. Fase pengerjaan

Setiap fase berakhir dengan sesuatu yang bisa dipakai dan diuji.

### Fase 0 — Fondasi (±2–3 hari)
- `go mod`, struktur repo, config, logger, SQLite + migrasi, CI (`go vet`, `staticcheck`, `go test -race`).
- Skrip `bench-mem` (ukur RSS idle dan di bawah beban) sejak awal.
- **Selesai bila**: binary start, `/healthz` OK, migrasi jalan, CI hijau.

### Fase 1 — Gateway OpenAI-compatible (±1 minggu)
- Provider `openai` (pass-through), koneksi API key, pemilihan koneksi + cooldown dasar.
- `/v1/chat/completions` (stream + non-stream), `/v1/models`.
- API key klien (hash), middleware auth, error format OpenAI.
- Admin API minimal (provider, connection, key) lewat REST + seed CLI.
- **Selesai bila**: Anda bisa mengganti `base_url` klien OpenAI ke gateway dan chat jalan lewat 1 provider nyata dengan streaming.

### Fase 2 — Router: combo, alias, fallback (±1 minggu)
- Alias, combo (fallback + round-robin sticky), aturan error → cooldown/backoff, model lock, retry sebelum byte pertama.
- Persistensi state cooldown.
- **Selesai bila**: combo 3 model tetap menjawab saat 1–2 target dipaksa gagal (test dengan upstream palsu).

### Fase 3 — Anthropic & Responses (±2 minggu) ⚠️ risiko tertinggi
- Format kanonik + decode/encode Anthropic Messages dan Responses.
- Provider `anthropic` (pass-through + translate dua arah).
- Tool call, thinking, streaming, `count_tokens`.
- Kumpulkan fixture nyata dan bangun golden test sebelum menulis translator.
- **Selesai bila**: Claude Code dan Codex CLI bisa dipakai penuh (tool call, streaming) melewati gateway ke provider OpenAI-compat dan Anthropic-compat.

### Fase 4 — Usage & retention (±3–4 hari)
- Pencatat async (batch), agregasi harian, pricing, retention terjadwal, `request_details` opsional.
- **Selesai bila**: angka token/biaya cocok dengan laporan upstream pada sampel uji.

### Fase 5 — Multi-user & dashboard (±2 minggu)
- Auth sesi, user/role, key self-service, ceiling model viewer.
- `openapi.yaml` final → tipe FE → 7 halaman inti, di-embed.
- **Selesai bila**: seluruh operasi harian bisa dilakukan dari dashboard tanpa menyentuh DB.

### Fase 6 — Antigravity (±1–2 minggu)
- OAuth Google, `format/gemini`, executor, retry transien, refresh terjadwal dengan jitter.
- Tracker kuota + halaman Quota; (opsional) rotasi berdasar kuota.
- **Selesai bila**: satu atau lebih akun Antigravity dapat dipakai lewat ketiga format klien, termasuk tool call dan thinking.

### Fase 7 — Pengerasan & rilis (±1 minggu)
- Audit keamanan (bagian 8), load test, tuning memori, Dockerfile (distroless/scratch), dokumentasi, rilis binary.

Total kasar: **8–10 minggu kerja paruh waktu**; Fase 1–3 sudah cukup untuk menggantikan pemakaian harian jika Antigravity belum mendesak (bisa digeser).

---

## 11. Risiko dan mitigasi

| Risiko | Dampak | Mitigasi |
|---|---|---|
| Translator thinking/tool call salah halus | Klien (Claude Code/Codex) error aneh | Fixture nyata + golden test dulu; pass-through sebisa mungkin |
| Antigravity berubah/ditutup | Fase 6 sia-sia | Isolasi paket; tidak jadi blocker fase lain |
| Stream putus di tengah | Respons terpotong | Event error eksplisit, catat di usage, tidak fallback setelah byte pertama |
| Kebocoran secret | Kunci upstream bocor | Enkripsi at-rest, redaksi log, key klien di-hash |
| Scope creep ("tambah provider X") | Proyek membengkak | Tambah provider = tambah `kind` baru hanya bila ada kebutuhan nyata |
| Memori naik karena request details | Target < 50 MB tak tercapai | Default mati, kompres, batas ukuran, retention ketat |

---

## 12. Keputusan (final, 2026-12-23)

| # | Topik | Keputusan |
|---|---|---|
| 1 | Modul / lisensi | `github.com/dchya24/ai-gateway`; lisensi **MIT**; repo GitHub dibiarkan kosong dulu |
| 2 | `/v1/embeddings` | **Masuk scope** (pass-through ke provider OpenAI-compat; Fase 1) |
| 3 | Responses API | **Stateless**; `previous_response_id` dijawab 400 yang jelas |
| 4 | `request_details` | Versi sederhana di Fase 4, **default mati**, per-key / sementara, retention pendek (7 hari), terkompresi |
| 5 | Deploy | Binary + Docker; **target utama Docker** (image `FROM scratch`/distroless) |
| 6 | Database | SQLite; akses lewat antarmuka di `store/` agar Postgres tetap mungkin |
| 7 | Rust harness | Memanggil gateway **lewat HTTP biasa** (tidak perlu library in-process) |
| 8 | Rotasi kuota Antigravity | **Ditunda** ke setelah Fase 6, tapi pemilik punya **> 2 akun**, jadi dijadwalkan sebagai Fase 6b |
| 9 | Dashboard | Satu origin (di-embed) |

Konsekuensi ke fase:
- Fase 1 bertambah `/v1/embeddings` (pass-through).
- Fase 6 dibagi: **6a** round-robin akun + halaman Quota; **6b** rotasi berdasar kuota (desain referensi: `docs/plans/2026-10-08-antigravity-quota-spread-rotation-design.md`).
- Fase 7 memprioritaskan Docker: image kecil, user non-root, volume `/data`, healthcheck, `docker-compose.yml` contoh.

---

## 13. Rujukan di repo lama
| Topik | Lokasi |
|---|---|
| Aturan error/cooldown | `open-sse/config/errorConfig.js`, `open-sse/services/accountFallback.js` |
| Combo & strategi | `open-sse/services/combo.js`, `src/sse/handlers/chat.js` |
| Translator | `open-sse/translator/{request,response,formats,schema}` |
| Antigravity | `open-sse/executors/antigravity.js`, `src/sse/services/antigravityQuota*.js`, `src/lib/oauth/providers/antigravity.js` |
| Guard/auth | `hono-server/guard.js`, `hono-server/userModelPolicy.js`, `src/lib/auth/*` |
| Retention | `hono-server/retention.js` |
| Optimasi memori | `docs/MEMORY_OPTIMIZATION.md`, `scripts/mem-bench.mjs` |
