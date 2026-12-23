Applies to: **Go 2.20.0** (2026-12-23) | Site: https://aerozhao.com

This is a personal technical blog: visitors read posts, download resources and use the public pages; signed-in editors and admins write posts, manage downloads, review guestbook entries and link requests, and inspect traffic analytics. This manual follows the visitor → editor → administrator → site owner workflow. Back-end management, permissions, review and backups are covered in the **Admin Manual**; server installation, Nginx, SSL and troubleshooting are covered in the **Deployment Manual**.

All three manuals are available only in **Help → Manual Center** in the admin area. The public site has no manual entry and does not expose server addresses, keys or credentials.

| Reader | Recommended chapters |
|---|---|
| Visitor | 1 and 2 |
| Editor / author | 2, 3 and 4 |
| Administrator / owner | All chapters; admin operations in the Admin Manual, deployment in the Deployment Manual |

## Contents

1. Quick start
2. Browsing, search and interaction
3. Accounts, roles and collaboration
4. Writing posts and downloads
5. Back-end operations
6. Analytics and IP rules
7. Data, backup and migration
8. FAQ

## 1. Quick start

### 1.1 Common entry points

| Page | URL | Purpose |
|---|---|---|
| Home | `/` | Post list, categories, search, site description |
| Post detail | `/post/<id>` | Body, tags, download resources |
| Guestbook | `/guestbook` | Public messages; the owner can hide or delete |
| Link request | `/apply-link` | Submit a friend-site request for review |
| Feedback | `/feedback` | Feature requests, bug reports, content corrections |
| Admin Manual Center | `/admin/manual` | User, Admin and Deployment manuals after sign-in; language switch in the header |
| Admin | `/admin` | Account required; registration is closed |

### 1.2 Login and sessions

- Accounts are created by the site owner. To request an account or reset a password, use Feedback or the contact address in the footer.
- The initial administrator password is owner information and is never included in the manuals.
- Sessions are stored in the database and last up to 12 hours by default. A service restart does not sign everyone out.
- The owner can adjust session lifetime and idle timeout in **Site settings → Sessions and security**.

### 1.3 Post status

| Status | Meaning | Visible on the public site |
|---|---|---|
| Published | Normal post | Yes |
| Draft | Unfinished or deliberately unpublished | No |
| Pending review | Submitted by an editor, waiting for approval | No |

### 1.4 Theme

The **Theme** selector in the top-right toolbar offers three reading palettes: Dark, Light and Sepia. Legacy browser values such as `paper`, `night` and `ocean` are normalized automatically.

- The choice is stored in the current browser only. It does not affect other visitors or the site default.
- The selector appears in the desktop sidebar and the narrow-screen toolbar, and both stay in sync.
- Clearing browser data or changing devices restores the site default.
- The page background is chosen by the site owner (Gradient mesh, Dusk, Sci-Fi, Anime, Tech or Solid). In 2.9.0 the background recedes behind the content: engineering grids and subtle paper texture identify the style without large light effects, and switching themes still re-tints it.
- The owner may also install a **theme package** for a full reskin; the footer contact block and feedback entry may change shape with it. Your light or sepia choice still wins, so a dark package never dims a bright palette.

### 1.5 Interface language

The public toolbar and the admin header both provide a **中文 / EN** switch.

- It translates interface text only: buttons, menus, form labels, statuses, notices and pagination. It does not translate post titles or bodies, category names, tags or site descriptions.
- The choice is stored in the `myblog_lang` cookie for one year and survives navigation, refresh and sign-in.
- In the admin area, the left navigation, lists, settings, backup, analytics, logs and form hints switch together. On the public site, the home page, post pages, guestbook, feedback, link request, visitor map, login page and 404 page switch as well.
- Manual bodies are stored in `MANUAL.md` / `MANUAL.en.md`, `ADMIN_MANUAL.md` / `ADMIN_MANUAL.en.md` and `DEPLOY.md` / `DEPLOY.en.md`. The English interface reads the English Markdown files when available.

## 2. Browsing, search and interaction

### 2.1 Home and post list

- The fixed left navigation lists categories with post counts. Below it is the **Visitor map**, showing public page views by province for the last 30 days: brighter colour means more views, with a Top 5 and a visited-region list. The section header and card footer both link to the full map. `/visit-map` shows the national map, total views, covered regions, a Top 10 and all 34 provincial-level counts. The right sidebar **Blog info** shows posts, categories, tags and days online only.
- The home page is a single-column knowledge index. Each post has a `KB-xxx` document number, with category, summary, update time and tags arranged as a document hierarchy. On narrow screens the left navigation collapses into a top bar and the visitor map becomes a one-line summary.
- The owner controls page size in **Site settings**. The old two/one-column switch was removed when the knowledge index was introduced.
- The home search box matches title, summary, body, category and tags. The query stays in the URL.
- Opening a post shows a table of contents, reading progress, code-copy buttons and newer/older post navigation. On narrow screens the outline moves above the body and starts collapsed.
- On long posts the browser remembers your reading position. Choose **Resume reading** to continue. Reaching the end clears the saved position. Later images load on demand, and small screens can use generated thumbnails for local images.
- Search engine visibility: every page emits a description, canonical link, Open Graph / Twitter card and structured data automatically. The home page carries a site SearchAction; post pages carry BlogPosting and BreadcrumbList. `/sitemap.xml`, `/rss.xml` and `/robots.txt` are generated automatically; admin sign-in and other plain pages are marked noindex. The share image uses the first body image, falling back to the default sharing image and then the site logo. The default description, keywords, default share image and site-wide indexing switch are configurable under **Site settings → SEO**.
- Anti-leech and anti-scraping: images and audio can only be embedded by this site and allowlisted hosts, other sites get 403; Python scripts, curl and headless browsers are rejected while search engines and the WeChat / QQ in-app browsers pass. Each page hides a trap link that bans a crawler's IP for a while when walked. Post pages also block web archive snapshots and can append a first-published credit. All of it is switchable under **Site settings → Anti-leech & anti-scraping**.

Common query parameters:

| Parameter | Example | Effect |
|---|---|---|
| `cat` | `/?cat=AI` | Filter by category |
| `tag` | `/?tag=K8s` | Filter by tag |
| `q` | `/?q=container` | Keyword search |
| `page` | `/?cat=AI&page=3` | Pagination; out-of-range values fall back to the last page |

### 2.2 Download resources

A post can expose multiple cloud-drive download items. The public site shows enabled items ordered by their sort value. If all are disabled, it shows “Downloads for this post are not available yet.” Each card shows the resource name, cloud provider, access code and notes such as version, size or archive password.

### 2.3 Comments

Every post has a comment section at the bottom, open to all visitors — no account, no sign-in.

1. Enter a nickname (required, shown publicly) and an email (optional, used only to notify you, never published), write 3–800 characters and press **Post comment**.
2. If the owner turned on review-before-publishing, you will see “Your comment was submitted and will appear after review”. With review off it appears in the list right away.
3. To answer a specific comment, press **Reply** under it: a “Replying to @name” bar appears and the text box is prefilled with `@name`. Press **Cancel reply** to drop it.
4. Replies nest only one level: answering a reply attaches to the same top-level comment instead of indenting forever.
5. A nickname may be followed by region and time, for example “Jiangsu · 12:41”; the owner can turn region display off.
6. Submissions are rate limited (default one per IP every 30 seconds). If you are told it is too soon, wait a moment.
7. Bodies are plain text: line breaks are kept, and typing `<b>` or `**bold**` shows the characters literally instead of formatting.

The owner can reject or delete inappropriate comments; deleting a comment also removes its replies, so just refresh the page to see the result.

### 2.4 Guestbook

Open `/guestbook` from the left navigation.

- Nickname is required and public; contact details are optional and visible only to the owner.
- Content must be 3–500 characters and appears in Recent messages immediately after submission.
- IP region is detected automatically. The public site shows only province or country; the full IP is visible to the owner. Public region display can be turned off in the admin area.
- One submission per IP every 60 seconds.
- The owner can show, hide or delete messages in the admin Guestbook page.

### 2.5 Link requests

Open `/apply-link` from the left navigation.

- Provide the site name, URL (http/https or a bare domain), and optionally a logo, description and contact details.
- The page shows the requirements, this site's information and accepted friend links.
- Approved requests are added to friend links automatically; withdrawn or rejected requests stop appearing.
- The **Friend links** control in the top-right of the home page expands accepted sites. Each item shows a logo or initial, site name and domain; two columns on desktop, one on narrow screens, with internal scrolling for long lists and an **Apply for a link** entry at the bottom.
- The owner reviews requests in **Link requests** and maintains accepted sites in **Friend links**.

### 2.6 Feedback

Open `/feedback` from the left navigation or the floating feedback tab.

- Types: feature request, bug report, content correction, other.
- Content must be 3–500 characters; contact details are optional and visible only to the owner.
- The current page URL is submitted automatically to help locate the issue.
- One submission per IP every 30 seconds. Screenshot upload is not supported; paste an image URL in the content instead.

After a guestbook message, link request or feedback is submitted, a shared success page shows a countdown and returns to the home page. The countdown and the explanatory text for all three pages are configured in **Site settings**. A countdown of 0 disables automatic return.

## 3. Accounts, roles and collaboration

### 3.1 Roles

| Role | Capabilities |
|---|---|
| Administrator | Manage all posts, users, categories, messages, links, analytics, site settings, system services and backups |
| Editor | Write own posts and manage own downloads; publishing may be subject to review |

The administrator maintains **Enabled / Disabled** and **Requires review** in **Users**. Repeated login failures trigger a temporary lock; the failure limit and lock duration are configured on the same page.

### 3.2 Shared editing

A post can be shared with other accounts:

1. Make sure an enabled account exists under **Users** (the grant list excludes yourself and the post author).
2. Open an **existing** post, click **Edit**, then use **Shared editing (N)** next to the save button; the panel sits at the bottom of the page.
3. Choose an account and click **Add grant**; revoke it from the same table with **Revoke**.
4. Grantees see a **Shared** marker after the author name in the list; clicking it jumps straight to that post's grants.

| Identity | Permissions |
|---|---|
| Author / administrator | Edit body, category, downloads and date; grant or revoke sharing; delete the post |
| Grantee | Edit body, category and downloads; cannot change the author, delete the post or re-share it |

Deleting a post moves it to Trash and keeps sharing records. Sharing records are removed only on permanent deletion or automatic expiry. Deleting an account removes its sharing grants, but its posts remain.

### 3.3 Review workflow

When review is enabled, an editor's published post becomes **Pending review** and is hidden from the public site. An administrator clicks **Approve** to publish it, or **Return** to turn it back into a draft. Posts written by administrators are not subject to review.

### 3.4 Account security and two-factor authentication

**Account → Account security** shows and manages the current account's password policy, session and FreeOTP status.

- Passwords are 12–64 characters by default and must contain upper case, lower case, digits and a special character. Spaces, the username and common weak fragments are rejected. Administrators can lower the minimum to 8 in **Users**. A change takes effect immediately and invalidates the old password.
- Administrators can require FreeOTP for all administrators or all accounts. With **Required**, an unbound account is sent to the binding page after login and cannot open other admin pages.
- FreeOTP supports QR scanning or manual key entry. The algorithm is TOTP / SHA1 / 6 digits / 30 seconds.
- After binding, each login requires a 6-digit code. If the device is lost, an administrator resets two-factor in **Users**, then the account binds again.
- Session lifetime, idle timeout and login lockout are configured in **Site settings → Sessions and security**.

## 4. Writing posts and downloads

### 4.1 Create and edit

The editor saves drafts in this browser by account and post. New posts share one draft slot. Restore or discard your draft after reloading. The toolbar supports live Markdown preview, cancelling the current upload and retrying failed files.

Use **Posts → New post** in the admin area. If an old post only has body content in a compatibility column, the editor backfills the original Markdown instead of showing an empty body. The post list defaults to 20 items per page and can switch to 10 / 20 / 50 / 100; the choice is remembered. The top search box matches title, summary, body, tags, category and author. Query, filters, page size and page number are kept in the URL.

New posts start with a five-part Markdown template: **Background → Steps → Configuration example → Verification → Notes**. A **Formatting guide** above the body explains headings, steps, lists, code blocks, links, images, local video and external video. Replace the placeholders directly.

A toolbar above the body handles images and video, so you never type paths by hand:

1. **Insert image** uploads the file and inserts the image syntax. PNG / JPG / GIF / WebP, up to 12MB each.
2. **Upload video** inserts a video element with native controls, scaled to the column width on the public site. MP4 / MOV / WebM, up to 300MB, with a percentage progress readout.
3. **Video URL** converts Bilibili (BV id, av id or page URL), YouTube and Vimeo links into their official players; direct `.mp4` / `.webm` links become a video element.
4. You can also drag files into the body field, or paste a screenshot with `Ctrl+V`.
5. Insertion follows the caret; if the field was never focused, content is appended at the end.

| Field | Description |
|---|---|
| Title | Required; used in lists and detail pages |
| Category | Dropdown, default **System**; maintained in **Categories** |
| Summary | One-line list description; if empty, extracted from the body |
| Tags | Comma-separated, e.g. `K8s,troubleshooting,containerd` |
| Publication date | `2024-08-15` or `2024-08-15 10:20:00`; empty means now |
| Body format | Markdown (recommended) or HTML; HTML renders as-is and should be used only for trusted content |
| Body | Markdown or HTML; new posts start with the replaceable template |
| Publish | Unchecked means draft and hidden from the public site |

The publication date controls ordering: the home and category pages sort newest first, and the detail page shows that date. Imported posts keep the original publication time where possible; edit the date in the editor to change it.

### 4.2 Markdown

| Content | Syntax |
|---|---|
| Heading | `# H1`, `## H2`, `### H3` |
| List | `- item` or `1. item` |
| Quote | `> quoted text` |
| Inline code | Wrap in backticks |
| Bold | Wrap in two asterisks |
| Code block | Wrap multiple lines in three backticks |
| Table | Pipe-separated columns with a separator row |
| Link | `[label](https://example.com)` |
| Image | `![alt](/static/uploads/file.png)` |
| Local video | `<video controls preload="metadata" src="/static/uploads/file.mp4"></video>` |
| Bilibili / YouTube | `<iframe src="https://player.bilibili.com/player.html?bvid=BV1xx411c7mD"></iframe>` |
| Caption | `<figure><img src="/static/uploads/x.png"><figcaption>text</figcaption></figure>` |

The public site renders on save; the editor keeps the original Markdown. HTML bodies bypass Markdown conversion. Prefer the five-part template for new posts, and put commands, configuration and errors in fenced code blocks labelled `bash`, `yaml`, `json` or similar.

A table needs a separator row:

```markdown
| Parameter | Description |
| --- | --- |
| wssa | sas |
```

A single `| wssa | sas |` line is treated as a paragraph, not a table. Scripts and dangerous tags inside table cells are sanitised; only the table structure and text remain.

### 4.3 Download resources

Each post supports up to 20 download rows, each independently enabled.

1. Fill the first row in **Downloads**, choose a cloud provider and click **+ Add download** to add more.
2. Rows with an empty resource name are skipped and not saved.
3. Remove a row with **Delete row** at its top-right; when only one row remains the button becomes **Clear row**.
4. To change an access code, sort order, note or enabled state separately, open the resource page from **Downloads (n)** in the post list.
5. The resource page supports add, edit, enable/disable and delete; the public site shows enabled items only.
6. Cloud provider options are maintained in **Site settings → Download providers**, one per line; an empty value restores the defaults.

### 4.4 Post list and bulk actions

The top of **Posts** filters by **All / Published / Draft / Pending review**, with category chips and a category dropdown that combine with status and keyword filters. Pagination uses Previous / Next and disables the unavailable direction. Select all, bulk publish, bulk unpublish, move to Trash and bulk grant are above the table. **Per page** switches between 10 / 20 / 50 / 100 and keeps the current category, filters and query.

- Select rows with the left checkboxes, or **Select all** for the current page, then apply a bulk action.
- Administrators can bulk-grant posts to a chosen account.
- **Auto-tag** adds tags to untagged posts based on content; existing tags are not overwritten.
- **Edit**, **Downloads (n)** and **Delete** open the editor, resource page and Trash flow respectively.

### 4.5 Trash

1. Deleting one or more posts moves them to **Trash**; they disappear from the public site and the normal list immediately.
2. Restore a single post, or permanently delete it.
3. **Empty trash** permanently deletes all trashed posts, downloads and sharing grants after confirmation.
4. Retention can be changed in **Custom retention** at the top of Trash, from 0 to 3650 days; 0 keeps items forever. It can also be set in **Site settings → Trash retention**. A new policy does not delete existing items immediately.
5. The backend checks every 30 minutes and permanently deletes expired items.
6. Trash is administrator-only. If an editor deletes their own post, an administrator must restore it.

### 4.6 Import

Two options:

- **Posts → Import posts** fetches URLs, one per line, up to 20 at a time; choose a default category and whether to publish immediately.
- **Backup & migration → Import posts JSON** merges by title and creation time and does not duplicate existing posts.

URL import reports each result: success, skipped (same title exists) or failed with a reason. Import only content you have the right to use; imported posts append the source link at the end of the body without adding a “repost” tag.

## 5. Back-end operations

### 5.1 Dashboard

`/admin` shows quick actions, post-status counts and today's traffic, plus security notices for administrators (initial password, direct-mode risk). The left navigation is grouped as **Content → Account → Operations → Site → Help**, with Sign out at the bottom and language switch plus **View site** at the top right.

### 5.2 Categories

**Categories** maintains name, description, sort order and status, and shows the number of posts in each category; clicking the count opens that category's post list. Renaming a category updates all posts in the same transaction. A category that still contains posts must be emptied or migrated before it can be deleted. Disabled categories disappear from the public site.

### 5.3 Users and permissions

**Users** creates and edits accounts, resets passwords, enables/disables accounts, sets roles and review requirements, and adjusts login lockout on the same page.

**Groups** label accounts for team or responsibility management. **Permissions** summarises administrators, editors, enabled accounts and shared grants so you can see who can edit which post.

### 5.4 Interactions

| Page | Purpose |
|---|---|
| Feedback | View All / Pending, mark handled or delete |
| Guestbook | View All / Hidden, show IP and region, toggle visibility or delete |
| Comment review | Handle post comments by All / Pending / Approved / Rejected, approve, reject or delete one by one or in bulk |
| Link requests | Review All / Pending / Approved / Rejected; approved requests become friend links |
| Friend links | Maintain name, URL, logo, sort order and enabled state |

Approved link requests join Friend links automatically; withdrawing or deleting an approved request hides the matching friend link. Contact details in messages and feedback are visible only in the admin area. Deleting interaction content is irreversible.

### 5.5 Site settings

| Group | Main items |
|---|---|
| Site information | Title, subtitle, launch date, owner's note, logo, ICP/police filing, GitHub URL |
| Appearance and lists | Default theme, page background, posts per page, friend-link note; the list is a unified knowledge index |
| Content | Download providers, trash retention, review scope |
| Sessions and security | Session lifetime, idle timeout, login lockout, analytics, security policy, suspicious-path blocking, rate limits, log retention, two-factor policy |
| Anti-leech & anti-scraping | Image/audio hotlink protection and allowlist, script UA blocking, honeypot, post crawl rate limit, no-archive, first-published credit |
| Interaction | Guestbook / link request / feedback / post comment switches, region display, page descriptions, success-page countdown |

Changes render on the public site and admin area immediately; theme, logo and contact changes do not require a restart. Before changing security policy, make sure you will not lock yourself out.

### 5.6 System and logs

**System & services** shows run mode, public URL, listen address, process, memory and uptime. The public URL is clickable and becomes a single-column card on narrow screens. It prefers `MYBLOG_PUBLIC_URL`; otherwise it is composed from `MYBLOG_DOMAIN`, scheme and port.

**Logs** configures level, maximum file size, rotation count, retention and cleanup interval, and shows recent log lines. The level is currently stored as configuration only; the standard library still writes every line and level filtering is not implemented.

## 6. Analytics and IP rules

Analytics records page and API requests, not form contents, and excludes `/static/` assets. Blocked requests are counted too.

The public **Visitor map** uses public page requests with status 200 from the last 30 days, excludes admin and API paths, and maps them to provinces with the offline IP database. It shows province totals only, never visitor IPs, cities or carriers. Overseas and internal traffic are counted separately; IPv6 is not yet mapped. `/visit-map` shows the enlarged national map, four totals, a Top 10 and all 34 provincial-level counts; unvisited regions remain at 0 and data is cached for 5 minutes. The desktop page keeps a small sidebar map marked “current page”; mobile hides it to avoid duplicating the main map.

### 6.1 Summary cards

| Metric | Meaning |
|---|---|
| Total views | All stored request records |
| Unique IPs | Distinct IPs across all records |
| Today | Requests since midnight |
| Blocked | Records with status 403 |
| Active rules | Enabled blacklist / whitelist entries |

### 6.2 Regions

The top half of **Analytics** embeds a China province map using the same source as the public map, switchable between 1 / 7 / 30 days.

- Summarises covered regions, domestic, overseas and internal traffic, and all 34 provincial-level counts.
- Overseas sources are grouped by country/region with the top 12 and their share; expand the list when there are more.
- **Top IPs** includes a region column showing country/province/city; long values show fully on hover.
- Mobile switches to a single column so the map and rankings do not squeeze each other.

### 6.3 Trends and filters

- Trend range: today / 7 days / 30 days, normalised to the busiest day in the range.
- Logs support 1 / 7 / 30 days and filtering by IP or path; the filter matches both.
- Raw and aggregated views paginate at 20 rows; out-of-range pages fall back to the last page.

### 6.4 Raw and aggregated views

| View | Best for |
|---|---|
| Raw | Checking time, IP, method, request, status and referrer line by line; investigating anomalies |
| Aggregated | Grouping by `IP + path without query + status`, with count, first/last visit and active days |

The aggregated view strips `?query`, so different parameters on one endpoint merge. Switch back to Raw to inspect parameters individually.

### 6.5 Aggregated rankings

- Top IPs: count and last visit, with direct **Block** / **Allow** actions.
- Popular pages: path without query and count.
- Referrers: sources with a Referer and their counts.
- Clients: full user agent collapsed to labels such as `Windows · Chrome`; hover shows the full string.

### 6.6 IP allow/block lists

Supported formats:

| Format | Example | Meaning |
|---|---|---|
| Single IP | `203.0.113.7` | IPv4 or IPv6 |
| Prefix wildcard | `1.2.3.*`, `1.2.3.` | Matches that prefix |
| IPv4 CIDR | `1.2.3.0/24` | Mask 0–32 |
| All | `*` | Matches every IP; use with care |

Rules:

- Add as **Block** or **Allow**, with an optional validity in hours; 0 means permanent.
- Re-adding the same IP and type updates the note and expiry and re-enables the rule without duplicates.
- Rules can be enabled, disabled or deleted; expired rules can be cleaned in one action.
- Top IPs and raw logs offer **Block** / **Allow** directly; the current visitor IP can be allow-listed in one click.

Evaluation order:

1. `127.0.0.1` and `::1` are always allowed.
2. Allow-listed IPs bypass the blacklist, rate limits and suspicious-path blocking.
3. Blacklisted requests receive 403.
4. Suspicious paths and over-limit requests are added to a temporary blacklist with an expiry.

Do not blacklist `*`; it blocks you too. Whitelisting `*` disables the security policy.

### 6.7 Log cleanup

- **Clean old logs by policy** deletes records older than **Site settings → Access log retention**; a retention of 0 is treated as 30 days.
- **Clear access logs** deletes every record and cannot be undone; it does not affect posts, accounts or IP rules.

### 6.8 IP database

**Site → IP database** maintains the IPv4 offline database shared by message regions and the visitor map; no rebuild or release is required.

| Item | Description |
|---|---|
| Built-in | Ships with the binary at `data/ip2region_v4.xdb` as a fallback |
| External | Loaded first at runtime from `data/ipdb/ip2region_v4.xdb`; missing or invalid files fall back to the built-in database |
| Default source | `https://cdn.jsdelivr.net/gh/lionsoul2014/ip2region@master/data/ip2region_v4.xdb` |
| Check interval | 24 hours by default, configurable 6–720 hours; first check one minute after start, then every 30 minutes to see whether it is due |
| Backup | Backs up before replacement to `data/ipdb/backup/`, keeping up to 8 copies |
| Upload limit | `.xdb` up to 64 MB; too-small or unparseable files are rejected |

Update methods:

1. **Automatic updates**: enable periodic checks, enter an HTTPS source and interval, and save. When due, the service conditionally requests the source, downloads to a temp file, validates it and tests `1.1.1.1` / `8.8.8.8`, backs up the old database and replaces it atomically. A 304 or unchanged SHA256 writes nothing.
2. **Check now**: run one check against the saved source, useful after changing the source.
3. **Local upload**: upload a new `.xdb`, for mirrors or manually verified files. Upload validates, backs up and hot-swaps.
4. **Rollback**: restore the most recent backup, or restore the built-in database and delete the external file.
5. **Recompute message regions**: messages store the region captured at submission, so old messages do not change automatically. Use **Recompute historical message regions** after changing databases. The visitor map is computed live and needs no recomputation.

Notes:

- Sources must use `https://`, contain no URL credentials, and cannot be `localhost`, `.local` or literal private/reserved IPs; self-hosted mirrors must also use HTTPS.
- The external database and backup directory must be writable by the service. Nginx deployments usually run as root, and `/opt/myblog/data/ipdb` is created automatically.
- Downloads depend on server connectivity. The default jsDelivr source is usually fast in China; GitHub raw may be slow or time out. Failures keep the old database and do not interrupt queries.
- A non-official upload shows “upstream commit not recorded”; its data date is the replacement date, while official sources report the upstream commit date.

If the site returns “403 Access denied”, the egress IP was probably rate-limited, matched a suspicious path or was blacklisted. Contact the owner with the time and network details.

## 7. Data, backup and migration

Posts, downloads, accounts, settings, access logs and IP rules are stored in the SQLite file `data/blog.db`.

- **Backup & migration → Download full-site package** bundles a consistent SQLite snapshot, uploads, theme CSS and `.env`, port, Nginx, systemd and TLS configuration. The database includes access records. Runtime log files and previous backups are excluded.
- **Automatic backup** supports daily / every 3 days / weekly and 3 / 7 / 14 / 30 copies; cleanup removes only backups generated by this app. The panel shows the last result and next run; **Back up now** creates one immediately.
- Backups use a consistent SQLite snapshot, write to a temporary file and replace atomically, so concurrent writing cannot produce a truncated package.
- **Restore** validates database integrity and package paths, then waits for **Restart and restore**. The database, uploads and theme CSS are replaced during service startup. A pre-restore backup is created automatically. Accounts, passwords and settings come from the package database, so confirm you know its administrator password.
- Only data is restored by default. To restore server configuration as well, tick **Also restore server configuration** on the pending page. The system validates `.env` paths, ports, Nginx, systemd and TLS, rolls back on failure and restarts again after success. Incompatible configuration can still make the site unreachable; use a maintenance window.
- **Initialise data** clears posts, trash, downloads, messages, link requests, feedback and access logs while keeping accounts, site settings, categories, friend links and IP rules. Uploads can be cleared optionally and are kept by default. A pre-initialise backup is created and the administrator password is required.
- **Export posts JSON** is for migration or archiving; **Import posts JSON** merges by title and creation time without duplicates.
- Full-site migration, database restore, Nginx/SSL, systemd and server troubleshooting are covered in the Deployment Manual.
- Do not place backups in a web-accessible directory. In production, back up daily and keep the last 7 days.

## 8. FAQ

**Why is my post “Pending review”?** Review is enabled; an administrator must approve it in the admin area.

**Why can't I see my post?** Check **Publish**. Drafts and pending posts are hidden from the public site.

**Why am I signed out quickly?** The owner may have shortened the session lifetime or idle timeout. Sign in again; the values are under **Site settings → Sessions and security**.

**Why do colours look wrong?** Try another theme or hard-refresh with Ctrl+F5. The theme is stored locally, so clearing browser data restores the default.

**Why did an import fail?** Common causes: the source blocks crawlers (403), the body is rendered by JavaScript, or a post with the same title exists and was skipped. Open the URL in a browser first to confirm the body is visible.

**Why are there 403s in analytics?** The IP was blacklisted, rate-limited or matched a suspicious path. Check the rule and expiry in **IP allow/block lists**.

**Why are posts still Chinese after switching to English?** Language switching translates interface text only. Post titles, bodies, categories and tags are site content and keep their original language.

**How do I get an account?** Use Feedback or the footer contact address to ask the owner.
