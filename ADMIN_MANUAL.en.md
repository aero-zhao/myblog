Applies to: **Go 2.20.0** (2026-12-23) | Site: https://aerozhao.com

This manual is for administrators and editors. It explains every admin page, the order of operations and important cautions. Visitor features, post formatting and public pages are covered in the **User Manual**; server installation, Nginx, SSL, systemd and release rollback are covered in the **Deployment Manual**.

> This manual contains no server accounts, SSH keys, initial passwords or database paths. It is available only in **Help → Manual Center** in the admin area; the public site has no manual entry. Server operations live in the Deployment Manual and are visible only to signed-in administrators.

## Contents

1. Login and account security
2. Admin navigation and dashboard
3. Content management
4. Users, groups and permissions
5. Interaction review
6. Site settings
6b. Theme packages
7. Analytics and IP policy
8. System status and logs
8b. Domain & HTTPS
9. Backup, restore and migration
10. Language and Manual Center
11. Launch checklist

## 1. Login and account security

### 1.1 Login

The admin entry is `/admin`; unauthenticated requests go to `/admin/login`. Accounts are created by administrators and registration is closed.

- Repeated login failures trigger a temporary lock. The failure limit and lock duration are configured in **Users**.
- Sessions are stored in the database and last up to 12 hours by default. A service restart does not immediately sign accounts out.
- Session lifetime and idle timeout are configured in **Site settings → Sessions and security**.

### 1.2 Passwords

- 12–64 characters by default, with upper case, lower case, digits and a special character. Spaces, the username and common weak fragments are rejected. Administrators can adjust the minimum to 8–64 in **Users → Password policy**; changes take effect immediately.
- A password change invalidates the old password immediately. Initial-password logins may be forced to change it first.
- If a password is lost, another administrator resets it in **Users**, or the server-side procedure in the Deployment Manual is used.

### 1.3 FreeOTP two-factor authentication

Administrators can bind FreeOTP in **Account → Account security**, and can require it for administrators or all accounts in **Site settings → Sessions and security**.

1. Open **Account security** and start FreeOTP binding.
2. Scan the QR code with FreeOTP, or enter the key manually.
3. The algorithm is TOTP / SHA1 / 6 digits / 30 seconds.
4. After binding, each login requires a 6-digit code.
5. If the device is lost, an administrator resets two-factor for that account in **Users**, then the account binds again.

With **Required** enabled, an unbound account is sent to the binding page after login and cannot access other admin pages.

## 2. Admin navigation and dashboard

The left navigation has five groups:

| Group | Pages |
|---|---|
| Content | Posts, New post, Import posts, Categories, Trash |
| Account | Users, Groups, Permissions, Account security |
| Operations | Feedback, Guestbook, Comment review, Link requests, Friend links, Analytics |
| Site | Site settings, IP database, System & services, Logs, Backup & migration |
| Help | Manual Center (User, Admin and Deployment manuals) |

The top right has the **中文 / EN** switch and **View site**. `/admin` shows quick actions, post-status counts, today's traffic and security notices; administrators also see permissions, system services and logs shortcuts.

Handle security notices first:

- The initial administrator password is still in use.
- Direct Go mode exposes the app port publicly; use Nginx with HTTPS in production.
- An account has not bound two-factor while the site requires it.

## 3. Content management

### 3.1 Post list

**Posts** supports:

- Status filter: All / Published / Draft / Pending review.
- Category chips and a category dropdown, combined with status and keyword filters.
- Keywords matching title, summary, body, tags, category and author.
- 10 / 20 / 50 / 100 items per page, remembered.
- Query, category, status, page size and page number stored in the URL.

Bulk actions: select all, publish, unpublish, move to Trash and bulk grant. Administrators can also auto-tag untagged posts; existing tags are never overwritten.

### 3.2 Writing

The editor saves the main article fields to this browser about 650 ms after you stop typing. Each account has a draft per existing post and one shared slot for a new post. Restore or discard a draft when you reopen the editor. Local drafts do not sync across devices. Clear drafts on shared devices.

In Markdown mode, **Live preview** uses the site's renderer for up to 2 MiB of text. Remote media stay disabled in the preview. Dropped files upload in order. You can cancel the current file or retry a failed upload.

Editor fields: title, category, summary, tags, publication date, body format, body and publish switch.

- Separate tags with commas, e.g. `K8s,troubleshooting,containerd`.
- Dates accept `2024-08-15` or `2024-08-15 10:20:00`; empty means now.
- Markdown is the default body format; HTML should be used only for trusted content.
- New posts start with a Background → Steps → Configuration example → Verification → Notes template.
- Leaving **Publish** unchecked saves a draft hidden from the public site.

Images and videos in the body: a toolbar sits above the body field, so you never type paths by hand.

1. **Insert image** uploads the file to `static/uploads`. Markdown mode inserts `![name](/static/uploads/post-….png)` and HTML mode inserts an `<img>` tag. PNG / JPG / GIF / WebP, up to 12MB each. Wait for the upload to finish before saving the post.
2. **Upload video** inserts `<video controls preload="metadata" …>`; the front end scales it to the column width with native controls. MP4 / MOV / WebM, up to 300MB. For anything larger, compress it or use an external player.
3. **Video URL** takes a link: Bilibili (BV id, av id or page URL), YouTube and Vimeo are converted to their official players, and direct `.mp4 / .webm` links become a video element. Unrecognised links are rejected with a hint.
4. You can also drag files into the body field, or paste a screenshot with `Ctrl+V`. Insertion happens at the caret; if the field was never focused, it appends at the end.
5. Only Bilibili, YouTube and Vimeo embed addresses are allowed through the sanitizer; other `<iframe>` sources are stripped on render.
6. Captions: the Markdown alt text is enough; for a centred caption use `<figure><img …><figcaption>text</figcaption></figure>`.

### 3.3 Downloads

Each post supports up to 20 download rows, each independently enabled.

1. Fill the resource name, provider, access code, sort order and note.
2. Rows with an empty name are skipped.
3. After saving, open **Downloads (n)** in the post list to maintain them separately.
4. The public site shows enabled rows only; when all are disabled it shows the unavailable notice.
5. Provider options are maintained in **Site settings → Download providers**, one per line; an empty value restores defaults.

### 3.4 Shared editing

A post can be shared with other accounts:

- Entry point: **Shared editing (N)** next to the save button in the post editor jumps to the grant table at the bottom; it only appears for saved posts.
- The account dropdown lists enabled accounts only, excluding yourself and the post author; when none qualify it points to **Users**.
- The author and administrators can grant or revoke sharing, change the date and delete the post.
- Grantees can edit the body, category and downloads but cannot change the author, delete or re-share.
- Shared posts show a **Shared** marker in the grantee's list.
- Sharing records survive a move to Trash and are removed on permanent deletion or expiry.

### 3.5 Review

With review enabled, an editor's published post becomes **Pending review** and is hidden. An administrator clicks **Approve** to publish or **Return** to turn it into a draft. Administrator posts are exempt.

### 3.6 Trash

Deleted posts move to Trash and can be restored or permanently deleted; the whole trash can be emptied.

- Retention is 0–3650 days; 0 keeps items forever.
- The backend checks every 30 minutes and permanently deletes expired items.
- Emptying or permanent deletion also removes downloads and sharing grants, after confirmation.
- Trash is administrator-only.

### 3.7 Import

- **Import posts** fetches URLs, one per line, up to 20 at a time; choose a default category and whether to publish.
- **Backup & migration → Import posts JSON** merges by title and creation time without duplicates.
- Import only content you may use; URL imports append the source link.

## 4. Users, groups and permissions

### 4.1 Users

Create and edit accounts, reset passwords, enable/disable, set roles, set review requirements and adjust login lockout on the same page.

| Role | Scope |
|---|---|
| Administrator | All posts, users, categories, interactions, analytics, settings, system, logs and backups |
| Editor | Own posts and downloads; review depends on site settings |

Disabled accounts cannot sign in but keep their posts. Deleting an account removes sharing grants; posts remain.

### 4.2 Groups

Groups label accounts for team or responsibility management. A group does not grant page permissions by itself.

### 4.3 Permissions

**Permissions** summarises administrators, editors, enabled accounts and shared grants so you can see who can edit which post. If an account should no longer have access, disable it first and then revoke its sharing grants.

## 5. Interaction review

| Page | Actions |
|---|---|
| Feedback | View all/pending, mark handled or delete; see the source page and contact details |
| Guestbook | View all/hidden, see IP and region, toggle visibility or delete |
| Link requests | Review all/pending/approved/rejected; approval adds a friend link |
| Friend links | Maintain name, URL, logo, sort order and enabled state |

- Contact details in messages and feedback are visible only in the admin area.
- Withdrawing or deleting an approved link request hides the matching friend link.
- Deleted interaction content cannot be restored; confirm there is nothing left to answer first.

### Comment review

**Operations → Comment review** handles visitor comments on posts. No sign-up is required: a visitor enters a nickname (required), an email (optional, never published) and the comment body.

1. Four tabs on top: All / Pending (N) / Approved / Rejected. The number is the current pending count and matches the badge in the left navigation.
2. Each row shows the nickname, the post, the comment text, IP and region, time and status. Replies carry a "reply #id" tag so you can see the context.
3. Per row: **Approve** publishes a pending comment, **Reject** takes it offline but keeps the record, **Delete** removes it for good (together with its replies).
4. Bulk: tick the checkboxes and use **Approve selected / Reject selected / Delete selected** above the table.
5. A wrong call is easy to undo — open the Rejected tab and approve it again.
6. Wide desktop screens keep all eight columns and the full action column. Narrower windows switch to stacked cards instead of squeezing the comment body. Rejecting a parent hides its replies from public lists and counts until the parent is approved again.

Whether comments need approval comes from **Site settings → Interaction**:

| Setting | Effect |
|---|---|
| Post comments | Off hides the comment section on every post; already submitted comments stay in the admin area |
| Review before publishing | On: new comments are pending and invisible to visitors. Off: they appear at once and can still be rejected later |
| Show comment region | Prints the IP region after the nickname, e.g. "Jiangsu" or "Beijing" |
| Comment interval per IP | Minimum seconds between two submissions from the same IP, default 30; 0 disables it, raise it if you get flooded |
| Comment intro | The hint text at the top of the comment section |

Comment bodies are plain text: line breaks are kept, and any HTML or Markdown is shown literally, so nobody can inject a script. When the hidden honeypot field is filled, the submission is stored as rejected and never reaches the pending queue.

## 6. Site settings

Since 2.18.0 the page is split into groups with a tab row pinned to the top-right corner of the card; all groups are still **one form**, so switching tabs never loses edits and one "Save" submits everything. Deep links such as `#set-look` or `#set-notice` land directly on a group. There are nine groups today.

| Group | Main items |
|---|---|
| Basic | Site title, subtitle, launch date, **home hero title and English kicker**, owner's note, posts per page, list layout, **number of items in the rail's "Recently updated"**, GitHub URL |
| Appearance | Default theme (dark / light / sepia only), page background, panel transparency, page motion; background music lives in Operations → Background music |
| Contact | Email, phone, QQ, WeChat, other channels, both QR URLs, plus the right-side contact dock and feedback dock switches |
| SEO | Default description, keywords, default share image (upload or external URL), site-wide indexing switch |
| Interaction | Feedback, guestbook, region display, link requests, comments, approval-before-publish, per-IP interval, per-page descriptions |
| Announcement | On/off, auto-close seconds, title, body (one paragraph per line) |
| Footer & filing | ICP/police filing, footer webring badge (image and link; image can be uploaded to your own site, a default one is built in) |
| Security & access | Session lifetime, idle timeout, login lockout, analytics, security policy, suspicious-path blocking, rate limits, log retention, two-factor policy |
| Anti-leech & anti-scraping | Master switch, image/audio hotlink protection and allowlist, script UA blocking and custom keywords, honeypot, post-page crawl rate limit and ban length, no-archive header, first-published credit |

Changes render immediately; theme, logo and contact changes do not require a restart. Before changing security policy, make sure you will not lock yourself out.

The hero block ("运维知识库 / OPERATIONS HANDBOOK") is edited in the **Basic** group: **hero title** and **hero kicker** only affect the home hero, independent of the site title used by the brand and the browser tab. Leave them empty to fall back to the defaults. The rail's "Recently updated" count accepts 1–20 (default 5).

The **SEO** group controls what search engines and social cards pick up: the **default description** applies to the home page, category/tag pages and posts without a summary, falling back to the owner's note when blank; **keywords** are comma-separated and written to `meta keywords`; the **default share image** can be uploaded to your site or set as an https URL, and the share order is post body image → default share image → site logo. The **block indexing site-wide** switch is only for staging or transition: it marks public pages `noindex,follow` while they stay reachable. Keep it off in production.

The **Anti-leech & anti-scraping** group is one master switch with six independent abilities. All are on by default except **post-page crawl rate limit**, which starts off so you can watch real traffic first. Changes apply on save, no restart:

- **Image / audio hotlink protection**: `/static/uploads/`, `/static/bg/` and `/static/music/` only accept requests from your own domain and the **allowlisted hosts**; other sites get 403. Put one host per line (protocol and path are stripped automatically); your own domain and aliases are covered already. Keeping **allow blank referer** on is recommended, otherwise visitors opening an image directly, or following a link from WeChat or an email, will see 403.
- **Script and scraper UA blocking**: blocks python-requests, scrapy, curl, wget, okhttp, go-http-client, headless browsers and common crawlers by default. Googlebot, Bingbot, Baiduspider, 360Spider, Sogou, Toutiao, the WeChat / QQ in-app browsers and social preview fetchers always pass, so indexing and link previews are unaffected. **Custom keywords** (one per line) block anything else you spot in the logs.
- **Honeypot**: every front page carries a link real visitors cannot see and never click. A scraper walking all links trips it and its IP is banned for a day (adjustable) — the ban shows up in Security & access → IP rules and can be lifted there. The trap URL is randomised on each restart, so hardcoded crawler rules cannot skip it.
- **Post-page crawl rate limit**: counts only the home page and `/post/`, independent of the site-wide rate limit. `0` disables it; any other value means "at most N requests per IP per 60 seconds", then the IP is banned for the number of minutes next to it.
- **No web archive**: adds `X-Robots-Tag: noarchive` to post pages. Search engines still index and snippet them, but cannot archive the full page, so mirror sites cannot copy the body wholesale.
- **First-published credit**: appends one line at the end of the post body — first published on your site, with the address, credit required for reprints. The stored content is untouched; turn it off and the line disappears.

Blocked requests get a short plain-text notice rather than an image, so an offending page simply shows a grey placeholder. If you are blocked by mistake (for example testing with curl), use a browser, temporarily switch the UA blocking off, or add the referring host to the allowlist.

The visit announcement popup is off by default. Once enabled it shows only on a visitor's **first** visit: title, body and seconds are hashed into a fingerprint kept in the browser, so editing any of them counts as a new announcement and shows it again to everyone. One paragraph per line; empty lines are skipped. Seconds `0` means manual close only; with a value the card shows "Closes in N s" and a progress bar, then closes itself. It can be dismissed with ×, the button, the overlay, or Esc.

Page background keeps eleven options: Orbit, Station window, Atrium, Data stream, Gradient mesh, Dusk, Sci-Fi, Anime, Sakura sky, Tech and Solid. In 2.9.0 they share the Operations Handbook visual language: subtle paper texture, engineering grids and restrained theme colour replace large soft light effects. Panels, article bodies and tables keep their own surfaces for readable contrast. Dark-first backgrounds (Sci-Fi, Anime, Tech, Dusk) automatically switch to a light-composed twin under the Light and Sepia themes instead of showing a black slab on a pale page.

Ambient motion follows the **background**, not the theme: Orbit/Sci-Fi use shooting meteors, Station/Atrium/Anime use drifting soft light, Data stream/Tech use a scan band, Gradient mesh/Dusk use warm dust, Sakura sky uses falling petals, and Solid has none. Switching theme only changes colours; switching background changes the effect. Each background card shows which effect it brings, and the effect dropdown can still force one effect or turn motion off.

Meteors (2.17.0, replacing the full-screen twinkle) are nine intermittent diagonal streaks with a gap between passes, so they never hold your attention. Streak colour follows the theme ink and the peak opacity drops to about a third on Light and Sepia, where a dark trail would otherwise read as a scratch. The old `stars` value is still accepted and resolves to meteors.

Background and theme remain independent. The built-in themes are Dark, Light and Sepia (the Sakura theme was retired in 2.15.0 and its stored value resolves to Light; the Sakura sky background stays). Old settings and theme-package values are normalized automatically. A visitor's selector affects only that browser, while the site default remains under the owner's control. Reduced-motion preferences are respected.

Both side rails now follow the theme: dark panel on Dark, pale green-grey panel with dark text on Light, warm cream panel with warm-black text on Sepia — the contact dock, the top tool capsule and the music player share the same palette. On wide screens the two rails are exact mirrors (same width, same top offset, same radius, same padding, with an equal gutter reserved on the right for the floating contact dock). The admin sidebar stays dark in every theme.

Background music is a standalone module: Operations → Background music (`/admin/music`). One playlist plus an on/off switch, default volume and autoplay, completely decoupled from theme and background — a visitor switching theme never changes the track. Audio can be uploaded there (MP3 / OGG / WAV / M4A / FLAC, 20MB each); files land in `/static/uploads/` and are appended to the playlist. The old per-theme keys (music_dark / light / sepia / sakura) are retired and cleared on save.

## 6b. Theme packages

Theme packages are the third appearance layer added in 2.7.0: built-in theme (palette baseline) → page background (bottom-layer glow) → theme package (full reskin plus layout variants). A package is a zip the owner uploads; it only changes looks, never templates, and never runs scripts, so you can restyle freely without breaking the page structure.

### 1. Upload and activate

1. Admin → Site → Themes.
2. To start from scratch, click **Download sample package** and edit `theme.json` and `theme.css`.
3. Zip it with `theme.json` at the zip root (do not wrap it in an extra folder).
4. Choose the file and click **Upload & install**; tick **Overwrite same id** to replace an older build.
5. Uploading does **not** activate anything. Check name, author, base theme, background, contact and feedback variants and size, then click **Activate**.

Activating does three things at once: switches the default theme to the package `base`, applies the `background` field, and switches the contact block and feedback entry to the variants declared in the package. **Turn off** returns to the built-in theme (site settings still apply), **Download** exports the installed package, and **Delete** only works for inactive packages. No restart is required.

### 2. What a package can change

| Item | Options |
|---|---|
| Palette (CSS variables) | Background, panels, borders, text, accent, chips, code blocks, state colors, shadow, left dock, background glows — 38 variables |
| Background | Keep the site setting, or pick Modern / Sci-Fi / Anime / Business / Tech / Gradient mesh / Dusk / Solid |
| Contact block | Inline row (default), cards, two-column list |
| Feedback entry | Right-edge drawer tab (default), bottom-left pill, navigation entry only |
| Extra CSS | Anything in `theme.css`, including packaged images and fonts under `assets/` |

Palette variables only apply to the built-in theme named by `base`: visitors who switch to a light or sepia theme keep the built-in palette instead of getting a dark skin on a pale canvas. `theme.css` always applies, so authors are asked to read colors via `var(--xxx)`.

### 3. Safety limits

- Zip only: ≤ 3 MB, single file ≤ 2 MB, total uncompressed ≤ 6 MB, ≤ 60 files.
- Whitelisted files: `theme.json`, `theme.css`, `preview.png|jpg|webp`, images and fonts under `assets/`.
- No `..`, absolute paths or backslashes inside the archive; files are unpacked to a temp directory and renamed into place, so a failed install never leaves a half-written theme.
- Variable values strip `url(`, `expression`, `javascript` and `{ } ;` so a package cannot inject extra CSS rules.
- Only administrators can upload, activate and delete; packages live in `themes/<id>/` under the site root and are not stored in the database.

Field reference, variable list, stable selectors and the pre-release checklist are in **THEME.en.md** next to this file (identical to the copy in the repository root).
## 7. Analytics and IP policy

Turning off analytics stops new access log entries. Existing records follow the retention policy. IP rules, scraping controls and rate limits continue to follow their own settings. The system page keeps aggregate request timings in memory.

Analytics records page and API requests, not form contents, excludes `/static/` assets and counts blocked requests.

### 7.1 Summary and regions

- Summary cards: total views, unique IPs, today, blocked, active rules.
- Trend range: today / 7 days / 30 days.
- The region panel embeds a China province map and summarises covered regions, domestic, overseas, internal and all 34 provincial-level counts.
- Overseas sources are grouped by country/region with the top 12; expand for the full list.
- **Top IPs** includes a region column; long values show fully on hover.

### 7.2 Raw and aggregated views

- Raw rows show time, IP, method, request, status and referrer, useful for investigating anomalies.
- Aggregated rows group by `IP + path without query + status` and show count, first/last visit and active days.
- Both paginate at 20 rows; out-of-range pages fall back to the last page.

### 7.3 IP allow/block lists

Supports single IPs, prefix wildcards (`1.2.3.*`), CIDR (`1.2.3.0/24`) and `*`. Rules can have an expiry in hours (0 = permanent) and can be enabled, disabled, deleted or cleaned when expired.

Evaluation order:

1. `127.0.0.1` and `::1` are always allowed.
2. Allow-listed IPs bypass the blacklist, rate limits and suspicious-path blocking.
3. Blacklisted requests receive 403.
4. Suspicious paths and over-limit requests enter a temporary blacklist with an expiry.

Do not blacklist `*`; whitelisting `*` disables the security policy.

### 7.4 Log cleanup and IP database

- **Clean old logs by policy** uses the retention configured in site settings; 0 is treated as 30 days.
- **Clear access logs** deletes every record and cannot be undone; posts, accounts and IP rules are unaffected.
- **IP database** supports automatic checks, check now, local upload, backup rollback and restoring the built-in database; **Recompute historical message regions** refreshes old messages after a change.

## 8. System status and logs

The system page samples database size, Go heap, disk use and host CPU every five minutes and retains 24 hours of history. CPU use needs two samples. Request and main query timings reset on startup. The slow operation counters use thresholds of 500 ms for requests and 100 ms for queries.

The backup success rate covers the latest 100 attempts. The overview and backup pages display failures until the next successful run of the same kind.

**System & services** shows run mode, public URL, listen address, process, memory and uptime. The public URL prefers `MYBLOG_PUBLIC_URL`; otherwise it is composed from domain, scheme and port.

**Logs** configures level, maximum file size, rotation count, retention and cleanup interval, and shows recent lines. The level is currently stored as configuration only; the standard library still writes every line and level filtering is not implemented.

Restarting the app, changing ports, expanding disks and systemd operations are server tasks covered by the Deployment Manual; the admin page only shows status and provides entry points.

## 8b. Domain & HTTPS

**Site → Domain & HTTPS** brings certificate issuance, enabling 443 and renewal into the admin, so you no longer need to SSH in. It requires Nginx proxy mode (`MYBLOG_MODE=nginx`) and a process running as root.

The status table shows the domain, listen address, Nginx config path, whether 443 is bound, certificate subject and expiry with days left, acme.sh path, certificate authority, renewal job, and the 443/80 probes. Fewer than 20 days left triggers a reminder; an expired certificate is highlighted in red.

The workflow has four steps:

1. **Issue certificate** runs `acme.sh --issue` with HTTP-01 validation against `/var/www/acme` by default. Port 80 must be reachable and the domain must point here.
2. **Install to Nginx** copies the certificate to `/etc/nginx/ssl/<domain>/fullchain.pem` and `privkey.pem`, and registers the post-renewal reload command.
3. **Enable HTTPS** writes the full config: 443 listener, www redirect, 444 for IP and unknown hosts, ACME directory always open. The old file is backed up as `.bak-<timestamp>` and a failed `nginx -t` rolls it back.
4. Tick **Redirect all port 80 traffic to HTTPS** to force HTTPS. It is refused while the 443 probe fails, so the site cannot be locked out.

**Renew now** forces a renewal; **Repair auto renewal** checks and restores the cron job (`35 5,11,17,23 * * *`) and re-registers the reload command. **Disable HTTPS** returns to port 80 only and keeps the certificate.

**Advanced settings** edits the acme.sh path, certificate authority (letsencrypt / zerossl / buypass), ACME challenge directory and certificate directory, so moving servers needs no code change. Every action result, including the tail of the acme.sh output, appears under **Last action**.

While the cloud security group blocks 443, HTTPS works locally on the server but not from outside; leave forced HTTPS off and keep HTTP alongside it.

## 9. Backup, restore and migration

### 9.1 Backup

- **Download full-site package** includes the SQLite snapshot with any access records, uploads, theme CSS and available server configuration. Application log files, previous backups, cached thumbnails, media trash and monitoring history are excluded.
- The app checks available space and streams manual downloads from a temporary archive. New archives include per-file SHA-256 checksums for detecting corruption. Use backups from trusted sources.
- Review unreferenced media before moving files to media trash. The check covers common media in the uploads root and includes saved drafts and trashed posts. Browser drafts, custom styles and external sites may still reference a file. Restore files from media trash or permanently delete them to reclaim space.
- **Automatic backup** supports daily / every 3 days / weekly and 3 / 7 / 14 / 30 copies; cleanup removes only backups generated by this app.
- The panel shows the last run, result and next run; **Back up now** creates one immediately.
- Do not place backups in a web-accessible directory. In production, back up daily and keep the last 7 days.

### 9.2 Restore

1. Upload a full-site package; the system validates database integrity and package paths.
2. Uploading only stages the package. A normal restart skips unconfirmed tasks, including tasks from older versions.
3. **Restart and restore** creates a fresh backup before restarting. The app verifies the new archive's checksums again before replacing the database, uploads and styles. If replacement fails, it attempts to restore the originals. Review the restore result and logs.
4. Only data is restored by default. To restore server configuration, tick **Also restore server configuration**; the system validates `.env`, ports, Nginx, systemd and TLS and rolls back on failure.
5. Accounts, passwords and settings come from the package database; confirm you know its administrator password.

Incompatible configuration can still make the site unreachable; use a maintenance window.

### 9.3 Initialise and migrate posts

- **Initialise data** clears posts, trash, downloads, messages, link requests, feedback and access logs while keeping accounts, site settings, categories, friend links and IP rules. Uploads can be cleared optionally and are kept by default.
- A pre-initialise backup is created and the administrator password is required.
- **Export posts JSON** is for migration or archiving; **Import posts JSON** merges by title and creation time without duplicates.

## 10. Language and Manual Center

The admin header switches **中文 / EN**. Language affects buttons, menus, form labels, statuses, notices and pagination only; post titles, bodies, category names, tags and site setting values are not translated.

**Help → Manual Center** contains:

| Manual | Content | Public |
|---|---|---|
| User Manual | Visitors, editors, post format and public features | Yes |
| Admin Manual | Admin operations, review, users, settings, backup | Yes |
| Deployment Manual | Install, upgrade, Nginx, SSL, systemd, troubleshooting | No, admin only |

The manuals read Markdown files from the application directory. Replacing a file and refreshing the page is enough; no service restart is required. English mode reads `MANUAL.en.md`, `ADMIN_MANUAL.en.md` and `DEPLOY.en.md`.

## 11. Launch checklist

Before publishing or changing the site:

1. The post is **Published**, the category and tags are correct, and downloads are enabled.
2. Check the home page, post detail and mobile layout; images, tables and code blocks render correctly.
3. New account roles, review settings and sharing grants match expectations.
4. Two-factor and security policy have not locked you out.
5. The latest backup succeeded and its administrator password is known.
6. Analytics shows no unusual 403 spike, and IP rules do not block normal visitors.
7. Switch between Chinese and English once and confirm the interface is complete. Post content staying in its original language is expected.
