# Theme Package Spec

Applies to: **Go 2.19.5** (2026-12-16) | Site: https://aerozhao.com

A theme package is a zip the site owner uploads at **Admin → Themes**. It never touches templates and never runs scripts: it only overrides **CSS variables**, adds extra CSS, and picks **layout variants** for the background, the contact block and the feedback entry. That keeps the page skeleton intact while letting you restyle freely.

Short version: **built-in themes own the palette baseline; a package reskins the same skeleton and decides how the background, contact details and feedback entry are laid out.**

---

## 1. Scope

| | |
| --- | --- |
| Allowed | Colors and shadows (CSS variables), card texture, radius, fonts (in extra CSS), background style (one of eight), contact layout (one of three), feedback layout (one of three), images and webfonts, admin preview image |
| Not allowed | Editing HTML templates, injecting JavaScript, replacing page structure, changing layout dimensions (fixed widths, large `position:fixed` blocks), loading third-party CDN assets |

Rule of thumb: **skin the appearance, never take over layout.** This keeps theme switching, upgrades and mobile layout safe.

---

## 2. Package layout

```
my-theme.zip
├── theme.json          required, manifest
├── theme.css           optional, loaded after backgrounds.css / skins.css / kb.css
├── preview.png         optional admin thumbnail (16:9, ≤ 400 KB)
└── assets/             optional images and fonts
    ├── noise.png
    └── title.woff2
```

- `theme.json` must sit at the zip root.
- Allowed extensions: `theme.json`, `theme.css`, `preview.png|jpg|webp`, and `png/jpg/jpeg/webp/svg/woff/woff2/css` under `assets/`.
- Limits: zip ≤ 3 MB, single file ≤ 2 MB, total uncompressed ≤ 6 MB, ≤ 60 files.
- No `..`, absolute paths, backslashes or directory escapes (zip-slip protection).

---

## 3. theme.json fields

```json
{
  "schema": 1,
  "id": "aurora-glass",
  "name": "极光玻璃",
  "name_en": "Aurora Glass",
  "version": "1.0.0",
  "author": "your-name",
  "homepage": "https://aerozhao.com",
  "description": "半透明玻璃卡片 + 青紫极光，联系方式卡片化",
  "description_en": "Translucent glass panels with a teal-violet aurora",
  "base": "dark",
  "background": "scifi",
  "contact": "cards",
  "feedback": "dock",
  "tokens": {
    "--accent": "#5eead4",
    "--panel": "rgba(18,26,40,.72)",
    "--glow1": "rgba(94,234,212,.26)"
  }
}
```

| Field | Required | Notes |
| --- | --- | --- |
| `schema` | no | Manifest version, currently `1`; higher values are rejected |
| `id` | yes | Unique id: starts with a lowercase letter, lowercase letters/digits/hyphens, 2–32 chars |
| `name` / `name_en` | yes / no | Shown in admin; `name_en` falls back to `name` |
| `version` | no | Package version, display only, default `1.0.0` |
| `author` / `homepage` | no | Up to 60 / 200 chars |
| `description` / `description_en` | no | One-liner, up to 200 chars |
| `base` | no | Built-in theme the token overrides apply to: `dark`/`light`/`sepia`, default `dark`. Activating the package also switches the site default theme to it. The old `paper` (→`sepia`), `night` (→`dark`) and `ocean` (→`dark`) are still accepted |
| `background` | no | Background switched on activation: `mesh`/`dusk`/`scifi`/`anime`/`tech`/`plain`; the old `aurora` (→`mesh`) and `biz` (→`plain`) are still accepted; empty keeps the current one |
| `contact` | no | `inline` (default, one row) / `cards` / `stack` (two-column list) |
| `feedback` | no | `drawer` (default, right-edge tab) / `dock` (bottom-left pill) / `plain` (nav entry only) |
| `tokens` | no | CSS variable overrides; unknown names and invalid values are silently dropped |

Because tokens are scoped to `base`, a visitor who switches to a light or sepia theme still gets the built-in palette. Styles in `theme.css` always apply, so always read colors via `var(--xxx)`.

---

## 4. Variable whitelist

Only these names can be overridden:

| Group | Variables |
| --- | --- |
| Background | `--bg` `--bg2` |
| Panels | `--panel` `--panel2` |
| Borders | `--line` `--line2` |
| Text | `--text` `--title` `--muted` |
| Accent | `--accent` `--accent-ink` `--accent2` |
| Chips | `--chip-bg` `--chip-bd` `--tag-bg` `--tag-bd` |
| Code / quotes | `--code-bg` `--quote-bg` |
| States | `--ok` `--warn` `--warn-bg` `--warn-bd` `--danger` |
| Shadow | `--shadow` |
| Left dock | `--dock` `--dock-panel` `--dock-text` `--dock-muted` `--dock-line` |
| Background glows | `--b1` `--b2` `--b3` `--b4` (since 2.8.5; the old `--glow1` `--glow2` `--glow3` still work as fallbacks for `--b1`~`--b3`) `--grid` `--grid2` `--wash` `--topwash` `--vignette` |

Values allow `#`, letters, digits, spaces, `.` `,` `%` `/` `(` `)` `+` `-`, max 80 chars. Values containing `{ } ;`, `url(`, `expression` or `javascript` are dropped; `rgba(...)` is fine.

---

## 5. Layout variants

The package drives data attributes on `<html>`:

```html
<html data-theme="dark" data-bg="scifi"
      data-skin="aurora-glass"
      data-skin-contact="cards"
      data-skin-feedback="dock">
```

- `data-skin-contact`: `inline` (one row, default), `cards` (one card per item), `stack` (two-column list with dashed rules)
- `data-skin-feedback`: `drawer` (right-edge tab, default), `dock` (bottom-left pill), `plain` (hide the floating entry, keep the sidebar nav item)

---

## 6. Writing theme.css

1. Always read colors from variables (`var(--panel)`), never hard-code a dark hex value.
2. Scope to your theme with `html[data-skin="your-id"]` when needed.
3. Avoid `@import` and external `url(https://...)`; avoid fixed sizes, `position:fixed` blocks and `z-index` overrides.
4. Stable hooks:

| Area | Selectors |
| --- | --- |
| Cards / panels | `.card` `.panel` `.widget` `.dock-panel` |
| Header | `.site-tools` `.topbar` `.brand` |
| Left dock | `.dock` `.dock-nav-a` `.dock-cat` `.dock-brand` |
| Footer | `.foot` `.foot-main` `.foot-block` `.foot-items` `.foot-item` `.foot-beian` |
| Feedback | `.fb-tab` `.fb-card` `.fb-form` `.fbk` |
| Post body | `.content` `.post` `.mdtable` `.tags` `.chip` |

---

## 7. Assets

Reference packaged files with the fixed prefix:

```css
html[data-skin="aurora-glass"] .card {
  background-image: url("/themes/aurora-glass/assets/noise.png");
}
```

Assets and `theme.css` are cached for 10 minutes.

---

## 8. Install / activate / disable / delete

1. Admin → Site → **Themes**.
2. Click **Download sample package** and edit it.
3. Zip it with `theme.json` at the root (do not add an extra folder level).
4. Choose the file, then **Upload & install**. Nothing is activated automatically.
5. Check the card: name, author, base theme, background, contact and feedback variants, size.
6. **Activate** switches the default theme to `base` and applies `background`.
7. **Turn off** returns to the built-in theme (site settings still apply).
8. **Download** exports the installed package; **Delete** only works when the package is not active.

No restart is required.

---

## 9. Validation

Installation validates zip integrity and size, path safety, file whitelist, manifest presence, JSON syntax, `id` format, `schema` version and duplicate ids (unless "Overwrite same id" is ticked). Files are unpacked into a temp directory and renamed into place, so a failure never leaves a half-installed theme.

---

## 10. FAQ

- **Nothing changed:** check that `base` matches the theme currently rendered, and that your variables are whitelisted and not dropped by value rules.
- **Ugly in light themes:** you hard-coded dark colors; switch to `var(--xxx)`.
- **Background changed after activating:** that is the `background` field working as intended.
- **Broken on mobile:** look for fixed widths or large `position:fixed` elements; breakpoints are 980px and 640px.
- **Need structural changes:** not supported by packages — that requires template changes.

---

## 11. Checklist

- [ ] `id`, `name`, `name_en`, `description` filled in
- [ ] `base`, `background`, `contact`, `feedback` match what you see
- [ ] Tokens use the whitelist only; no hard-coded colors in `theme.css`
- [ ] Reviewed under `dark`, `light` and `sepia`
- [ ] Footer and feedback entry do not overlap at 1280px and 390px
- [ ] `preview.png` is 16:9 and ≤ 400 KB
- [ ] Zip root holds only `theme.json`, `theme.css`, `preview.png`, `assets/`
