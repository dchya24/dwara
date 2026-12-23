# dwara — Brand Identity & Design System Guide
> **Agent Harness Reference (`@dwara_modern_heritage`)**  
> Gunakan dokumen ini sebagai *single source of truth* saat merancang UI, menulis *copywriting*, membuat komponen frontend, maupun menghasilkan aset visual untuk produk **dwara**.

---

## 1. Product Overview & Ecosystem Context
* **Product Name:** `dwara` (selalu gunakan huruf kecil / *lowercase* pada logo dan branding resmi)
* **Category:** AI Gateway & Proxy
* **Tagline:** *One gateway to every intelligence.*
* **Core Philosophy:** Berasal dari kata Jawa Kuno / Sanskerta ***dwāra*** (द्वार) yang berarti gerbang, pintu masuk, atau ambang. Dalam arsitektur candi Jawa, *dwara* adalah titik transisi yang menjaga keamanan, menyaring akses, dan mengarahkan setiap langkah ke ruang yang tepat.
* **Ekosistem Produk Terkait (Pola 5 Huruf, Jawa Kuno):**
  * `takka` — Agent Harness
  * `karta` — Email Client
  * `tatta` — Klip Video dengan AI
  * `dwara` — AI Gateway & Proxy

### Tiga Pilar Fungsi `dwara`
1. **Single Entry (Satu Gerbang):** Menyatukan akses ke berbagai model AI (OpenAI, Anthropic, Gemini, model lokal) di balik satu *endpoint* yang seragam.
2. **Gatekeeper (Penjaga Ambang):** Mengamankan API key, menerapkan *rate limiting*, *caching*, dan *guardrails*.
3. **Intelligent Routing (Pengarah Aliran):** *Load balancing*, *fallback* otomatis, dan pemilihan jalur tercepat/termurah.

---

## 2. Visual Direction (`@dwara_modern_heritage`)
* **Gaya Visual:** *Modern Heritage Tech* — perpaduan antara estetika arsitektur candi/gerbang Jawa Kuno yang kokoh dan simetris dengan antarmuka *developer-first* yang gelap, bersih, tajam, dan minimalis.
* **Ikonografi & Logo:**
  * Siluet **Candi Bentar / gerbang terbelah Jawa Kuno** yang disederhanakan menjadi garis vektor geometris simetris.
  * Ruang kosong di tengah melambangkan **portal / jalur transit jaringan** (*routing transit*).
  * Gunakan ketebalan garis (*stroke*) yang konsisten dengan warna *Gilded Bronze* (`#C89B54`) di atas latar *Andesite Charcoal* (`#111315`).
  * **Hindari:** Gradien mencolok ala *cyberpunk*, warna neon berlebihan, ilustrasi 3D kompleks, atau ornamen tradisional yang terlalu ramai.

---

## 3. Color Palette & Design Tokens

Gunakan aturan proporsi **60-30-10**:
* **60%** *Andesite Charcoal* & *Temple Slate* (ruang latar, permukaan bersih)
* **30%** *Lontar Cream* & *Ash Stone* (tipografi dan informasi)
* **10%** *Gilded Bronze* (identitas brand) & *Gateway Teal* (status/sinyal aktif)

| Token Name | Hex Code | Peran & Penggunaan |
| :--- | :--- | :--- |
| `--bg-primary` | `#111315` | **Andesite Charcoal** — Latar utama UI *dark mode*, header, terminal, kanvas |
| `--bg-surface` | `#1C1F24` | **Temple Slate** — Latar kartu dashboard, panel log, modal, *container* |
| `--accent-brand` | `#C89B54` | **Gilded Bronze** — Logo, ikon utama, CTA penting, *highlight* brand |
| `--accent-signal` | `#2DD4BF` | **Gateway Teal** — Status *online/healthy*, indikator *routing* aktif, *low latency* |
| `--text-primary` | `#F2EFE9` | **Lontar Cream** — Teks utama di atas latar gelap (hangat, tidak silau) |
| `--text-muted` | `#8E959E` | **Ash Stone** — Teks sekunder, label metadata, *placeholder*, timestamp |

### CSS Variables (Ready to Use)
```css
:root {
  --dwara-bg-primary: #111315;
  --dwara-bg-surface: #1C1F24;
  --dwara-border-subtle: rgba(242, 239, 233, 0.08);
  --dwara-accent-bronze: #C89B54;
  --dwara-accent-teal: #2DD4BF;
  --dwara-text-primary: #F2EFE9;
  --dwara-text-muted: #8E959E;
  --dwara-font-sans: 'Inter', -apple-system, BlinkMacSystemFont, sans-serif;
}
```

### Tailwind Config Snippet
```javascript
// tailwind.config.js
module.exports = {
  theme: {
    extend: {
      colors: {
        dwara: {
          charcoal: '#111315',
          slate: '#1C1F24',
          bronze: '#C89B54',
          teal: '#2DD4BF',
          cream: '#F2EFE9',
          stone: '#8E959E',
        },
      },
      fontFamily: {
        sans: ['Inter', 'sans-serif'],
      },
    },
  },
};
```

---

## 4. Typography
* **Font Family:** `Inter` (Sans-serif)
* **Heading / Wordmark:** `Bold (700)` — Gunakan *letter-spacing* sedikit rapat (`-0.02em`) untuk judul besar dan logo `dwara`.
* **Body & UI Copy:** `Regular (400)` — Bersih, mudah dipindai, ukuran standar `14px`–`16px`.
* **Code / Terminal / Metrics:** Gunakan *monospace* standar (misal: `JetBrains Mono` atau `ui-monospace`) untuk *endpoint*, API key, *latency logs*, dan *payload JSON*.

---

## 5. Voice, Tone & Copywriting Rules
* **Tone:** Tegas, tenang, teknis namun elegan, *developer-first*.
* **Prinsip Bahasa:** Singkat dan langsung ke inti (*low noise*). Hindari bahasa pemasaran yang hiperbolis.
* **Contoh Microcopy:**
  * Hero Headline: `One gateway to every intelligence.`
  * Subheadline: `Route, guard, and scale every model through a single unified threshold.`
  * Status Healthy: `All gates operational` (dengan dot warna `#2DD4BF`).
  * Primary CTA: `Get API Key` / `Deploy Gateway`

---

## 6. Agent Instructions (Do's & Don'ts)
* **DO:** Selalu gunakan *dark mode* berbasis `#111315` sebagai tampilan bawaan (*default*).
* **DO:** Gunakan `#2DD4BF` (*Gateway Teal*) secara spesifik hanya untuk metrik aktif, koneksi berhasil, dan visualisasi aliran data.
* **DO:** Jaga *whitespace* yang lega dan gunakan *border* tipis transparan (`1px solid rgba(242, 239, 233, 0.08)`) alih-alih bayangan (*drop shadow*) yang berat.
* **DON'T:** Jangan gunakan warna putih murni (`#FFFFFF`) untuk teks utama atau hitam pekat (`#000000`) untuk latar belakang.
* **DON'T:** Jangan menulis nama produk dengan huruf kapital semua (`DWARA`) pada wordmark; gunakan `dwara`.