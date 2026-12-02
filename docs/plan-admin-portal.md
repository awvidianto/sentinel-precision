# Plan: Portal Admin — Pentest sebagai Layanan Mingguan

Status: **disetujui; F0-F7 selesai, F8 berjalan**
Branch: `feat/admin-portal` (dibuat dari `origin/main` @ `44f0b43`)
Repo: `awvidianto/sentinel-precision`

## 1. Tujuan

Membuka Sentinel Precision sebagai layanan pentest berlangganan mingguan yang bisa dioperasikan
oleh **satu admin non-teknis**, tanpa admin pernah menyentuh prompt, agent, atau konfigurasi LLM.

Unit produk: **satu host, satu minggu, satu laporan.**

- Klien hanya menyerahkan subdomain (sampai 5 aktif per bulan per company, bisa diganti).
- Admin memasukkan subdomain, mengunggah dokumen landasan, mengisi profil klien, lalu mengajukan task.
- Operator menyetujui; task berjalan terjadwal; laporan keluar mingguan dan ditinjau operator
  sebelum diteruskan ke klien.
- Footprint ke produksi klien dijaga berlapis supaya tidak mengotori database dan tidak membuat
  sistem down.

## 2. Bukan tujuan (sekarang)

- PDF bertemplate, email notifikasi, billing, portal self-serve untuk klien.
- Wildcard/`*.domain` — hanya host eksplisit.
- Multi-company dalam satu task.
- Refactor besar; semua perubahan bersifat aditif agar merge dari `upstream` tetap murah.

## 3. Peran

| Peran | Cakupan |
|---|---|
| `operator` (Anda) | Semua fitur lama, plus approve/reject, kelola template, kelola user admin, kelola jadwal, kelola kategori |
| `admin` (staf internal) | Company ber-flag `is_client`, inventaris host, dokumen, task draft, report read-only. **Tidak** melihat prompt, agent, tool, LLM, kategori, traffic, command, chat |

Satu instance, satu admin, banyak company. Wewenang ditegakkan di server (`requireRole`), bukan
hanya dengan menyembunyikan menu.

## 4. Keputusan yang sudah dikunci

| # | Keputusan |
|---|---|
| 1 | Tabel `users` + password per user, role `operator`/`admin`, JWT membawa `user_id` + `role` |
| 2 | Admin hanya melihat company ber-flag `is_client` |
| 3 | Portal pada aplikasi yang sama, path `/portal` |
| 4 | Profil LLM untuk generate prompt terpisah dari profil eksekusi pentest |
| 5 | Approval **per task** + batch approve per company |
| 6 | Edit setelah approved → otomatis balik ke `awaiting_approval` |
| 7 | Kategori menempel pada template; tanpa enum, tanpa pilihan admin |
| 8 | **1 task = 1 host**; 5 subdomain = 5 task |
| 9 | Tanpa infrastruktur dari kita (inbox, staging, akun). Semua diserahkan ke agent + Artex |
| 10 | Upload file milik sendiri: boleh. Upload massal / galeri publik: tolak |
| 11 | Pembayaran: berhenti di redirect gateway, tidak ada transaksi nyata |
| 12 | Jendela jalan dipilih operator saat approve |
| 13 | Circuit breaker: retry otomatis terbatas, lalu eskalasi ke review |
| 14 | Akun test dihapus otomatis di akhir engagement |
| 15 | Laporan ditinjau operator dulu sebelum diteruskan ke klien |

## 5. Model data (aditif)

- `users(id, username, password_hash, role, disabled, created_by, created_at, updated_at)`
- `companies` + `is_client`, `industry`, `region`, `scale`, `portal_status`
- `company_hosts(company_id, hostname, status, created_by, created_at, retired_at)` — tanpa wildcard,
  unik per (company, hostname), maksimal 5 aktif (soft)
- `host_schedules(host_id, weekday, window_start, window_end, timebox_seconds, rate_rps, enabled)`
- `host_accounts(host_id, username, password_enc, email, created_at, last_used_at, retired_at)`
- `company_documents(company_id, kind, filename, path, uploaded_by, status, note, reviewed_by, reviewed_at)`
  dengan `kind in (authorization_letter, nda, sow)`; **tidak memblokir run**
- `prompt_templates(nkey, engagement, version, body, active, updated_by)`
- `tasks` + `approval_status(none|pending|approved|rejected)`, `approved_by`, `approved_at`,
  `created_by`, `prompt_snapshot`, `prompt_template_version`, `rejected_reason`, `schedule_id`
- `prompt_runs(task_id, llm_profile_id, inputs jsonb, output jsonb, status, error)`
- `footprint_ledger(task_id, host_id, action, detail, reverted_at)` — akun dibuat, write dilakukan,
  apa yang perlu dibersihkan klien
- Setting `portal.prompt_profile_id` (hanya untuk generate prompt, bukan eksekusi)

Retensi: task `done` → akun host dihapus (job harian), artefak masuk ledger sebagai
"mohon hapus" bila tidak bisa di-undo sendiri.

## 6. Pipeline prompt

Tiga lapis, supaya LLM tidak pernah bisa melemahkan doktrin:

1. **Doktrin** — verbatim dari template berversi: default read-only, write budget, self-reversible
   only, evidence minimization, ROE, focus areas, deliverable. Tidak pernah ditulis LLM.
2. **Header** — dirender deterministik dari form (company, industri, region, skala, ref dokumen,
   host tunggal, sibling host sebagai konteks, model auth, timebox, rate). LLM hanya mengisi
   narasi konteks bisnis dan menandai fitur inti.
3. **Constraints** — diturunkan dari doktrin, deterministik, masuk `task_constraints` sebagai deny/allow
   dan dirender sebagai blok prioritas tertinggi di system prompt planner/worker
   (`agent/constraints.go`).

Aturan tambahan:

- Output LLM JSON ketat `{name, task, description, goal}`; `max_tokens` dibatasi; satu retry.
- Validasi server: host di prompt ⊆ host tersimpan, tanpa `*`, `goal` tidak kosong, deny block ada.
- Gagal → fallback deterministik, task ditandai "needs attention".
- Snapshot disimpan; prompt hidup tidak dapat diedit admin.
- Model: profil LLM OpenAI-compatible yang sudah terdaftar di akun operator, dipilih lewat
  `portal.prompt_profile_id`.

### Revisi template

Template lama (`pentest-scope-template.md`) dibuat untuk 5 host satu laporan. Seed baru
`config/prompt-templates/pentest-web-host.md`:

- satu host utama, sibling host sebagai konteks read-only
- cross-domain test jadi task terpisah yang dijalankan manual operator
- baris write budget diskalakan ke 1 host
- larangan upload massal, transaksi berbayar, trigger email/SMS/push ke user nyata

## 7. Alur kerja

```
Operator: seed template + pilih profil LLM prompt + buat user admin
        ↓
Admin: buat company (is_client, profil) → tambah host → unggah dokumen
        ↓
Admin: ajukan task per host → prompt dirender + snapshot
Task = awaiting_approval
        ↓
Operator: batch review per company → set jendela jalan → approve / reject
        ↓
Run terjadwal (jam sepi, rate ceiling, timebox, circuit breaker)
        ↓
Findings + report markdown (English, read-only untuk admin)
        ↓
Operator review → forward ke klien
```

Setelah engagement selesai, akun test dihapus otomatis dan sisa artefak tercatat di ledger.

## 8. Anti-footprint dan anti-down

| Kontrol | Implementasi |
|---|---|
| Default read-only | Doktrin verbatim + deny constraint otomatis |
| Write budget | 1 host: maksimal 2 akun sendiri; hanya objek milik akun itu |
| Allow sempit | Registrasi (via inbox disposable), login, reset, ubah/hapus profil sendiri, satu file upload kecil, batalkan order sendiri |
| Deny keras | Konten publik/komentar/review, data pihak ketiga, bulk, email/SMS/push ke user nyata, transaksi berbayar, SQL write |
| Host-lock | Deny request ke host di luar daftar; host temuan hanya di-flag |
| Rate ceiling | `rate_rps` per host, dijaga pacing yang ada (`traffic/pace.go`) |
| Run window | Hanya di jendela yang dipilih operator saat approve |
| Timebox | `timeout_seconds` per task |
| Concurrency cap | Maks N task paralel per company |
| Circuit breaker | 403/429/5xx beruntun atau latensi memburuk → pause, retry backoff maksimal 3× dalam window, lalu eskalasi ke review |
| Kill switch | Hentikan semua task satu company |
| Audit pasca-run | Laporan write: akun dibuat, non-GET, artefak tersisa; ditampilkan di layar review |

### Email verifikasi tanpa infrastruktur kita

Urutan fallback, seluruhnya dikerjakan agent:

1. Jalur tanpa verifikasi (guest checkout, verifikasi opsional).
2. Inbox disposable lewat tool kecil (`http_request` ke API mail.tm/1secmail) atau lewat browser MCP;
   link verifikasi diambil dari inbox.
3. Gagal semua (mis. OTP SMS) → host ditandai `auth-blocked`, task tetap jalan pada permukaan
   tanpa auth, dan header mencatatnya.

Kredensial disimpan per host (`host_accounts`) sehingga tidak ada registrasi ulang tiap minggu.

## 9. Report

- Markdown, bahasa Inggris, read-only untuk admin, tanpa tombol copy.
- Sumber: report findings yang sudah ada (`report/report.go`).
- Halaman host menampilkan deretan minggu + status temuan (baru / masih ada / hilang) memakai
  dedup fingerprint + join by asset yang sudah ada.
- PDF bertemplate menyusul di fase terpisah.

## 10. Fase

| Fase | Isi | Kriteria selesai |
|---|---|---|
| F0 ✅ | Dokumen plan ini + seed template per-host | Plan disetujui, template ter-seed |
| F1 ✅ | `users`/role, login multi-user, shell `/portal`, `requireRole` | Admin tidak bisa memanggil API terlarang; operator tetap utuh |
| F2 ✅ | Company `is_client` + profil + inventaris host + kuota 5 aktif | Admin hanya melihat company client; host tervalidasi tanpa wildcard |
| F3 ✅ | Dokumen TA/NDA/SoW, upload privat, review operator | Unggah/tinjau jalan tanpa memblokir run |
| F4 ✅ | Template berversi + pipeline prompt + setting profil LLM | Fallback deterministik terbukti; snapshot tersimpan |
| F5 ✅ | Approval, batch approve, gate run, audit write | Task tak bisa jalan tanpa `approved` |
| F6 ✅ | Jadwal mingguan, reuse akun, ledger footprint, circuit breaker, kill switch | Run mingguan otomatis jadi draft; breaker menghentikan badai request |
| F7 ✅ | Report read-only + histori mingguan | Admin bisa membaca, tidak bisa mengubah |
| F8 | Tes role + e2e, dokumentasi, hardening | Uji negatif per peran lolos |

Urutan wajib; tiap fase dapat di-merge sendiri. F0–F1 tidak menyentuh `main`.

## 11. Risiko

- **Drift upstream** — perubahan aditif: tabel, route, dan file baru; sentuhan minimal di
  `requireAuth`, `server.go`, sidebar.
- **Bocor wewenang** — setiap endpoint portal ber-`requireRole`; uji negatif per fase.
- **Kebocoran dokumen klien** — disimpan di luar workspace yang bisa di-list, akses via handler.
- **Registrasi lewat inbox disposable ditolak situs** — tercakup fallback `auth-blocked`.
- **Retry storm** saat breaker aktif — batas 3 percobaan + cap konkurensi.

## 12. Terbuka

- Ambang circuit breaker (jumlah 403/429/5xx dan kenaikan latensi) — diusulkan 5 kegagalan
  beruntun dalam 10 menit atau latensi >3× baseline.
- Masa retensi artefak ledger sebelum ditandai "mohon hapus" ke klien.
