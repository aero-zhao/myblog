package main

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base32"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/skip2/go-qrcode"
)

const passwordPolicyDefaultMinLen = 12
const passwordPolicyMaxLen = 128

type PasswordPolicy struct {
	MinLen            int
	RequireUpper      bool
	RequireLower      bool
	RequireDigit      bool
	RequireSpecial    bool
	ForbidUsername    bool
	ForbidCommonWords bool
}

func loadPasswordPolicy(st Settings) PasswordPolicy {
	min := parseIntDefault(st["pwd_min_len"], passwordPolicyDefaultMinLen)
	if min < 8 {
		min = 8
	}
	if min > 64 {
		min = 64
	}
	return PasswordPolicy{
		MinLen:            min,
		RequireUpper:      settingBool(st, "pwd_req_upper", true),
		RequireLower:      settingBool(st, "pwd_req_lower", true),
		RequireDigit:      settingBool(st, "pwd_req_digit", true),
		RequireSpecial:    settingBool(st, "pwd_req_special", true),
		ForbidUsername:    settingBool(st, "pwd_forbid_name", true),
		ForbidCommonWords: settingBool(st, "pwd_forbid_common", true),
	}
}

func settingBool(st Settings, key string, def bool) bool {
	v, ok := st[key]
	if !ok || strings.TrimSpace(v) == "" {
		return def
	}
	return v == "1"
}

func (p PasswordPolicy) Description() string {
	parts := []string{fmt.Sprintf("%d–%d 位", p.MinLen, passwordPolicyMaxLen)}
	var required []string
	if p.RequireUpper {
		required = append(required, "大写字母")
	}
	if p.RequireLower {
		required = append(required, "小写字母")
	}
	if p.RequireDigit {
		required = append(required, "数字")
	}
	if p.RequireSpecial {
		required = append(required, "特殊字符")
	}
	if len(required) > 0 {
		parts = append(parts, "必须包含"+strings.Join(required, "、"))
	}
	parts = append(parts, "不能包含空格")
	if p.ForbidUsername {
		parts = append(parts, "不能包含用户名")
	}
	if p.ForbidCommonWords {
		parts = append(parts, "不能使用常见弱密码")
	}
	return strings.Join(parts, "，")
}

func (p PasswordPolicy) Validate(username, pw string) string {
	n := len([]rune(pw))
	if n < p.MinLen {
		return fmt.Sprintf("密码至少 %d 位", p.MinLen)
	}
	if n > passwordPolicyMaxLen {
		return fmt.Sprintf("密码不能超过 %d 位", passwordPolicyMaxLen)
	}
	var upper, lower, digit, special bool
	for _, r := range pw {
		switch {
		case unicode.IsSpace(r):
			return "密码不能包含空格"
		case unicode.IsUpper(r):
			upper = true
		case unicode.IsLower(r):
			lower = true
		case unicode.IsDigit(r):
			digit = true
		case unicode.IsPunct(r) || unicode.IsSymbol(r):
			special = true
		}
	}
	var missing []string
	if p.RequireUpper && !upper {
		missing = append(missing, "大写字母")
	}
	if p.RequireLower && !lower {
		missing = append(missing, "小写字母")
	}
	if p.RequireDigit && !digit {
		missing = append(missing, "数字")
	}
	if p.RequireSpecial && !special {
		missing = append(missing, "特殊字符")
	}
	if len(missing) > 0 {
		return "密码必须包含" + strings.Join(missing, "、")
	}
	name := strings.ToLower(strings.TrimSpace(username))
	if p.ForbidUsername && len([]rune(name)) >= 3 && strings.Contains(strings.ToLower(pw), name) {
		return "密码不能包含用户名"
	}
	if p.ForbidCommonWords {
		weak := []string{"123456", "password", "qwerty", "admin", "letmein", "welcome", "passw0rd", "abc123", "111111", "000000"}
		low := strings.ToLower(pw)
		for _, w := range weak {
			if strings.Contains(low, w) {
				return "密码包含常见弱密码片段，请更换"
			}
		}
	}
	return ""
}

func passwordPolicyError(username, pw string) string {
	return loadPasswordPolicy(Settings{}).Validate(username, pw)
}

func twofaRequired(st Settings, u *User) bool {
	if u == nil {
		return false
	}
	switch strings.ToLower(strings.TrimSpace(st["twofa_policy"])) {
	case "all":
		return true
	case "admin":
		return u.Role == "admin"
	default:
		return false
	}
}

func tokenHash(token string) string {
	h := sha256.Sum256([]byte("myblog-token$" + token))
	return hex.EncodeToString(h[:])
}

type loginChallenge struct {
	UID      int64
	Expires  int64
	Attempts int
}

func (a *App) pending2FA(r *http.Request) (*User, *loginChallenge, bool) {
	c, err := r.Cookie("pending2fa")
	if err != nil || c.Value == "" {
		return nil, nil, false
	}
	var ch loginChallenge
	err = a.DB.QueryRow(`SELECT uid,expires_at,attempts FROM login_challenges WHERE token_hash=?`, tokenHash(c.Value)).
		Scan(&ch.UID, &ch.Expires, &ch.Attempts)
	if err != nil {
		return nil, nil, false
	}
	if ch.Expires < time.Now().Unix() || ch.Attempts >= 5 {
		_, _ = a.DB.Exec("DELETE FROM login_challenges WHERE token_hash=?", tokenHash(c.Value))
		return nil, nil, false
	}
	u, err := getUserByID(a.DB, ch.UID)
	if err != nil || u.Enabled != 1 {
		return nil, nil, false
	}
	return u, &ch, true
}

func (a *App) verifyTwoFALogin(w http.ResponseWriter, r *http.Request) {
	u, ch, ok := a.pending2FA(r)
	if !ok {
		a.Auth.clearPending2FA(w)
		http.Redirect(w, r, "/admin/login?err=4", http.StatusSeeOther)
		return
	}
	code := strings.TrimSpace(r.FormValue("code"))
	usedRecovery := false
	valid := false
	if u.TOTPEnabled == 0 || strings.TrimSpace(u.TOTPSecret) == "" {
		valid = true
	} else if isSixDigits(code) && verifyTOTP(u.TOTPSecret, code, time.Now()) {
		valid = true
	} else if remaining, yes := consumeRecoveryCode(u.TOTPRecovery, code); yes {
		valid = true
		usedRecovery = true
		_, _ = a.DB.Exec("UPDATE users SET totp_enabled=0,totp_secret='',totp_recovery=? WHERE id=?", remaining, u.ID)
	}
	if !valid {
		attempts := ch.Attempts + 1
		if attempts >= 5 {
			_, _ = a.DB.Exec("DELETE FROM login_challenges WHERE token_hash=?", tokenHash(cookieValue(r, "pending2fa")))
			lockMin, _ := strconv.Atoi(getSettings(a.DB)["login_lock_minutes"])
			if lockMin < 1 {
				lockMin = 30
			}
			_, _ = a.DB.Exec("UPDATE users SET failed_count=0,locked_until=? WHERE id=?", time.Now().Unix()+int64(lockMin*60), u.ID)
			a.Auth.clearPending2FA(w)
			http.Redirect(w, r, "/admin/login?err=3&min="+strconv.Itoa(lockMin), http.StatusSeeOther)
			return
		}
		_, _ = a.DB.Exec("UPDATE login_challenges SET attempts=? WHERE token_hash=?", attempts, tokenHash(cookieValue(r, "pending2fa")))
		http.Redirect(w, r, "/admin/2fa?err=1&left="+strconv.Itoa(5-attempts), http.StatusSeeOther)
		return
	}
	_, _ = a.DB.Exec("DELETE FROM login_challenges WHERE token_hash=?", tokenHash(cookieValue(r, "pending2fa")))
	a.Auth.clearPending2FA(w)
	a.Auth.issueSession(w, r, u)
	if usedRecovery {
		http.Redirect(w, r, "/admin/security?msg="+urlq("恢复码已验证，原动态码已解绑，请重新绑定 FreeOTP"), http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, postLoginPath(u), http.StatusSeeOther)
}

func cookieValue(r *http.Request, name string) string {
	c, err := r.Cookie(name)
	if err != nil {
		return ""
	}
	return c.Value
}

func isSixDigits(s string) bool {
	if len(s) != 6 {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func newTOTPSecret() string {
	b := make([]byte, 20)
	_, _ = rand.Read(b)
	return base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(b)
}

func totpCodeAt(secret string, t time.Time) (string, bool) {
	s := strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(secret), " ", ""))
	s = strings.TrimRight(s, "=")
	raw, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(s)
	if err != nil || len(raw) == 0 {
		return "", false
	}
	endpoint := uint64(t.Unix() / 30)
	var buf [8]byte
	binary.BigEndian.PutUint64(buf[:], endpoint)
	mac := hmac.New(sha1.New, raw)
	mac.Write(buf[:])
	sum := mac.Sum(nil)
	off := int(sum[len(sum)-1] & 0x0f)
	code := (int(sum[off])&0x7f)<<24 | int(sum[off+1])<<16 | int(sum[off+2])<<8 | int(sum[off+3])
	return fmt.Sprintf("%06d", code%1000000), true
}

func verifyTOTP(secret, code string, now time.Time) bool {
	code = strings.TrimSpace(code)
	if !isSixDigits(code) {
		return false
	}
	for offset := int64(-1); offset <= 1; offset++ {
		want, ok := totpCodeAt(secret, now.Add(time.Duration(offset*30)*time.Second))
		if ok && hmac.Equal([]byte(want), []byte(code)) {
			return true
		}
	}
	return false
}

func otpauthURI(username, secret, issuer string) string {
	label := url.PathEscape(issuer + ":" + username)
	v := url.Values{}
	v.Set("secret", secret)
	v.Set("issuer", issuer)
	v.Set("algorithm", "SHA1")
	v.Set("digits", "6")
	v.Set("period", "30")
	return "otpauth://totp/" + label + "?" + v.Encode()
}

func qrDataURI(text string) string {
	img, err := qrcode.Encode(text, qrcode.Medium, 240)
	if err != nil {
		return ""
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(img)
}

func secretGroups(secret string) string {
	var b strings.Builder
	for i, r := range secret {
		if i > 0 && i%4 == 0 {
			b.WriteByte(' ')
		}
		b.WriteRune(r)
	}
	return b.String()
}

func recoveryHash(code string) string {
	norm := strings.ToUpper(strings.ReplaceAll(strings.ReplaceAll(strings.TrimSpace(code), "-", ""), " ", ""))
	h := sha256.Sum256([]byte("myblog-recovery$" + norm))
	return hex.EncodeToString(h[:])
}

func generateRecoveryCodes(n int) ([]string, string) {
	codes := make([]string, 0, n)
	hashes := make([]string, 0, n)
	for i := 0; i < n; i++ {
		raw := make([]byte, 6)
		_, _ = rand.Read(raw)
		plain := base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(raw)
		plain = plain[:10]
		codes = append(codes, plain[:5]+"-"+plain[5:])
		hashes = append(hashes, recoveryHash(plain))
	}
	return codes, strings.Join(hashes, "\n")
}

func consumeRecoveryCode(stored, code string) (string, bool) {
	norm := strings.ToUpper(strings.ReplaceAll(strings.ReplaceAll(strings.TrimSpace(code), "-", ""), " ", ""))
	if len(norm) < 8 {
		return stored, false
	}
	target := recoveryHash(norm)
	lines := strings.Split(strings.TrimSpace(stored), "\n")
	for i, line := range lines {
		if subtle.ConstantTimeCompare([]byte(strings.TrimSpace(line)), []byte(target)) == 1 {
			remaining := append(append([]string{}, lines[:i]...), lines[i+1:]...)
			return strings.Join(remaining, "\n"), true
		}
	}
	return stored, false
}

func recoveryCount(stored string) int {
	if strings.TrimSpace(stored) == "" {
		return 0
	}
	return len(strings.Split(strings.TrimSpace(stored), "\n"))
}

func (a *App) verifyTwoFAPage(w http.ResponseWriter, r *http.Request) {
	st := getSettings(a.DB)
	if _, _, ok := a.pending2FA(r); !ok {
		http.Redirect(w, r, "/admin/login?err=4", http.StatusSeeOther)
		return
	}
	msg := ""
	switch r.URL.Query().Get("err") {
	case "1":
		msg = `<p class="err">动态码错误，请确认手机时间准确后重试。</p>`
	}
	left := r.URL.Query().Get("left")
	if left != "" {
		msg += `<p class="meta">本次登录还可尝试 ` + esc(left) + ` 次。</p>`
	}
	body := `<div class="login-wrap"><div class="login-card"><p class="eyebrow">FREEOTP</p><h1>两步验证</h1><p class="meta">输入 FreeOTP 当前的 6 位动态码，或使用一次性恢复码。</p>` + msg +
		`<form method="post" action="/admin/2fa" class="stack-form"><input name="code" inputmode="numeric" autocomplete="one-time-code" maxlength="16" required autofocus placeholder="6 位动态码 / 恢复码"><button class="btn" type="submit">验证并登录</button></form><p class="meta"><a href="/admin/logout">取消登录</a></p></div></div>`
	a.renderFront(w, r, "两步验证", body, st, "zh", "", "", "", true, nil)
	w.Header().Set("Cache-Control", "no-store")
}

func (a *App) adminPasswordPage(w http.ResponseWriter, r *http.Request) {
	u, ok := requireLogin(a, w, r)
	if !ok {
		return
	}
	pwd := loadPasswordPolicy(getSettings(a.DB))
	errv := r.URL.Query().Get("err")
	msg := ""
	switch errv {
	case "current":
		msg = `<p class="err">当前密码不正确</p>`
	case "same":
		msg = `<p class="err">新密码不能与当前密码相同</p>`
	case "confirm":
		msg = `<p class="err">两次输入的新密码不一致</p>`
	case "weak":
		msg = `<p class="err">` + esc(pwd.Description()) + `</p>`
	case "save":
		msg = `<p class="err">密码保存失败，请重试</p>`
	default:
		if errv != "" {
			msg = `<p class="err">` + esc(errv) + `</p>`
		}
	}
	notice := ""
	if u.MustChangePass == 1 || r.URL.Query().Get("forced") == "1" {
		notice = `<section class="sec-warn"><b>首次登录必须修改密码</b><ul><li>当前账号由管理员创建或密码已被重置。</li><li>完成修改前不能进入后台其他页面。</li></ul></section>`
	}
	body := notice + `<section class="panel form"><h2>修改密码 <span class="adm-hint">` + esc(pwd.Description()) + `</span></h2>` + msg +
		`<form method="post" action="/admin/password" class="formrow"><label>当前密码<input name="current_password" type="password" autocomplete="current-password" required></label><label>新密码<input name="password" type="password" autocomplete="new-password" minlength="` + strconv.Itoa(pwd.MinLen) + `" maxlength="` + strconv.Itoa(passwordPolicyMaxLen) + `" required></label><label>确认新密码<input name="confirm_password" type="password" autocomplete="new-password" minlength="` + strconv.Itoa(pwd.MinLen) + `" maxlength="` + strconv.Itoa(passwordPolicyMaxLen) + `" required></label><button class="btn" type="submit">保存新密码</button></form>` +
		`<p class="meta">保存后会保留当前登录，同时退出该账号的其他会话。当前密码仍为旧密码时不能设置相同新密码。</p></section>`
	a.renderAdmin(w, r, u, "修改密码", "首次登录或管理员重置后必须修改", "security", body, "")
}

func (a *App) adminSecurity(w http.ResponseWriter, r *http.Request) {
	u, ok := requireLogin(a, w, r)
	if !ok {
		return
	}
	st := getSettings(a.DB)
	pwd := loadPasswordPolicy(st)
	if u.TOTPEnabled != 1 && strings.TrimSpace(u.TOTPSecret) == "" {
		u.TOTPSecret = newTOTPSecret()
		_, _ = a.DB.Exec("UPDATE users SET totp_secret=? WHERE id=?", u.TOTPSecret, u.ID)
	}
	msg := r.URL.Query().Get("msg")
	errv := r.URL.Query().Get("err")
	var notice string
	if errv != "" {
		notice = `<section class="sec-warn"><b>操作未完成</b><ul><li>` + esc(errv) + `</li></ul></section>`
	}
	if r.URL.Query().Get("enroll") == "1" || (twofaRequired(st, u) && u.TOTPEnabled != 1) {
		notice += `<section class="sec-warn"><b>管理员要求启用 FreeOTP 双因素</b><ul><li>完成绑定前不能进入后台其他页面。</li><li>手机安装 FreeOTP，扫描二维码或手动输入密钥。</li></ul></section>`
	}
	policy := map[string]string{"off": "未强制，可自愿绑定", "admin": "所有管理员必须绑定", "all": "所有后台账号必须绑定"}[st["twofa_policy"]]
	if policy == "" {
		policy = "未强制，可自愿绑定"
	}
	required := twofaRequired(st, u)
	status := `<span class="ustate on">已绑定</span>`
	if u.TOTPEnabled != 1 {
		status = `<span class="ustate off">未绑定</span>`
	}
	tfa := ""
	if u.TOTPEnabled == 1 {
		disable := ""
		if !required {
			disable = `<button class="btn ghost" type="submit" form="totpDisable" onclick="return confirm('解绑后登录将只校验密码，确定？')">解绑 FreeOTP</button>`
		}
		tfa = `<p><b>当前状态：</b>` + status + `　<b>恢复码：</b>` + strconv.Itoa(recoveryCount(u.TOTPRecovery)) + ` 个未使用</p>` +
			`<p class="meta">管理员策略：` + esc(policy) + `。登录时需要密码 + FreeOTP 动态码。</p>` +
			`<div class="formrow"><form method="post" action="/admin/security/totp/recovery"><button class="btn ghost" type="submit" onclick="return confirm('重新生成后旧恢复码立即失效，确定？')">重新生成恢复码</button></form>` + disable + `</div>` +
			`<form id="totpDisable" method="post" action="/admin/security/totp/disable"></form>`
	} else {
		issuer := firstNonEmpty(st["site_title"], "IT 运维笔记")
		uri := otpauthURI(u.Username, u.TOTPSecret, issuer)
		qr := qrDataURI(uri)
		qrHTML := ""
		if qr != "" {
			qrHTML = `<img class="totp-qr" src="` + qr + `" alt="FreeOTP 绑定二维码" width="240" height="240">`
		}
		tfa = `<div class="totp-enroll"><div class="totp-qr-wrap">` + qrHTML + `<p class="meta">用 FreeOTP 扫描二维码</p></div><div class="totp-steps">` +
			`<p><b>手动输入密钥</b><br><code class="totp-secret">` + esc(secretGroups(u.TOTPSecret)) + `</code></p>` +
			`<p class="meta">账号：` + esc(u.Username) + `　类型：基于时间 TOTP　算法 SHA1　6 位　30 秒</p>` +
			`<p class="meta">FreeOTP 操作：添加账户 → 扫描二维码；无法扫码时选择手动输入，粘贴上面的密钥。</p>` +
			`<form method="post" action="/admin/security/totp/enable" class="formrow"><label>输入 FreeOTP 当前 6 位动态码完成绑定<input name="code" inputmode="numeric" autocomplete="one-time-code" maxlength="6" pattern="[0-9]{6}" required></label><button class="btn" type="submit">验证并启用</button></form>` +
			`</div></div>`
	}
	body := notice + `<div class="adm-stats sm"><div class="adm-stat"><span>账号</span><b style="font-size:17px">` + esc(u.Username) + `</b></div><div class="adm-stat"><span>双因素</span><b style="font-size:17px">` + status + `</b></div><div class="adm-stat"><span>管理员策略</span><b style="font-size:15px">` + esc(policy) + `</b></div></div>` +
		`<section class="panel form"><h2>修改密码</h2><p class="meta">` + esc(pwd.Description()) + `。</p><a class="btn ghost" href="/admin/password">修改登录密码</a></section>` +
		`<section class="panel"><h2>FreeOTP 双因素 <span class="adm-hint">TOTP / SHA1 / 6 位 / 30 秒</span></h2>` + tfa + `</section>`
	a.renderAdmin(w, r, u, "账户安全", "密码强度、FreeOTP 双因素与恢复码", "security", body, msg)
}

func (a *App) adminTOTPEnable(w http.ResponseWriter, r *http.Request) {
	u, ok := requireLogin(a, w, r)
	if !ok {
		return
	}
	code := strings.TrimSpace(r.FormValue("code"))
	if !verifyTOTP(u.TOTPSecret, code, time.Now()) {
		http.Redirect(w, r, "/admin/security?err="+urlq("动态码不正确，请确认手机时间自动同步后重试"), http.StatusSeeOther)
		return
	}
	codes, stored := generateRecoveryCodes(8)
	if _, err := a.DB.Exec("UPDATE users SET totp_enabled=1,totp_recovery=? WHERE id=?", stored, u.ID); err != nil {
		http.Redirect(w, r, "/admin/security?err="+urlq("启用失败，请重试"), http.StatusSeeOther)
		return
	}
	a.renderRecoveryCodes(w, r, u, codes, "FreeOTP 已启用")
}

func (a *App) adminTOTPRecovery(w http.ResponseWriter, r *http.Request) {
	u, ok := requireLogin(a, w, r)
	if !ok {
		return
	}
	if u.TOTPEnabled != 1 {
		http.Redirect(w, r, "/admin/security?err="+urlq("请先启用 FreeOTP"), http.StatusSeeOther)
		return
	}
	codes, stored := generateRecoveryCodes(8)
	if _, err := a.DB.Exec("UPDATE users SET totp_recovery=? WHERE id=?", stored, u.ID); err != nil {
		http.Redirect(w, r, "/admin/security?err="+urlq("生成失败，请重试"), http.StatusSeeOther)
		return
	}
	a.renderRecoveryCodes(w, r, u, codes, "恢复码已重新生成")
}

func (a *App) renderRecoveryCodes(w http.ResponseWriter, r *http.Request, u *User, codes []string, title string) {
	var items strings.Builder
	for _, code := range codes {
		items.WriteString(`<li><code>` + esc(code) + `</code></li>`)
	}
	body := `<section class="sec-warn"><b>恢复码只显示这一次</b><ul><li>请抄到纸上或保存到离线密码库，不要放在公开网盘。</li><li>每个恢复码只能使用一次；使用后原 FreeOTP 绑定会自动解除，需要重新绑定。</li><li>如果设备丢失且没有恢复码，请让其他管理员在用户管理里重置双因素。</li></ul></section>` +
		`<section class="panel"><h2>` + esc(title) + ` <span class="adm-hint">8 个一次性恢复码</span></h2><ul class="recovery-list">` + items.String() + `</ul><p class="meta">离开本页后无法再次查看。</p><a class="btn" href="/admin/security">返回账户安全</a></section>`
	a.renderAdmin(w, r, u, title, "一次性恢复码", "security", body, "")
}

func (a *App) adminTOTPDisable(w http.ResponseWriter, r *http.Request) {
	u, ok := requireLogin(a, w, r)
	if !ok {
		return
	}
	if twofaRequired(getSettings(a.DB), u) {
		http.Redirect(w, r, "/admin/security?err="+urlq("管理员策略要求当前账号必须启用 FreeOTP，不能自行解绑"), http.StatusSeeOther)
		return
	}
	_, _ = a.DB.Exec("UPDATE users SET totp_enabled=0,totp_secret='',totp_recovery='' WHERE id=?", u.ID)
	http.Redirect(w, r, "/admin/security?msg="+urlq("已解绑 FreeOTP"), http.StatusSeeOther)
}

func (a *App) saveTwoFAPolicy(w http.ResponseWriter, r *http.Request, u *User) {
	if u.Role != "admin" {
		http.Redirect(w, r, "/admin?msg="+urlq("只有管理员可以修改双因素策略"), http.StatusSeeOther)
		return
	}
	p := r.FormValue("twofa_policy")
	if p != "off" && p != "admin" && p != "all" {
		p = "off"
	}
	_ = setSetting(a.DB, "twofa_policy", p)
	http.Redirect(w, r, "/admin/users?msg="+urlq("FreeOTP 双因素策略已保存"), http.StatusSeeOther)
}

func (a *App) savePasswordPolicy(w http.ResponseWriter, r *http.Request, u *User) {
	if u.Role != "admin" {
		http.Redirect(w, r, "/admin?msg="+urlq("只有管理员可以修改密码策略"), http.StatusSeeOther)
		return
	}
	min, err := strconv.Atoi(strings.TrimSpace(r.FormValue("pwd_min_len")))
	if err != nil || min < 8 || min > 64 {
		http.Redirect(w, r, "/admin/users?msg="+urlq("最小长度需在 8–64 位之间"), http.StatusSeeOther)
		return
	}
	_ = setSetting(a.DB, "pwd_min_len", strconv.Itoa(min))
	for _, key := range []string{"pwd_req_upper", "pwd_req_lower", "pwd_req_digit", "pwd_req_special", "pwd_forbid_name", "pwd_forbid_common"} {
		v := "0"
		if r.FormValue(key) == "1" {
			v = "1"
		}
		_ = setSetting(a.DB, key, v)
	}
	http.Redirect(w, r, "/admin/users?msg="+urlq("密码策略已保存，新建账号、重置密码和下次改密立即生效"), http.StatusSeeOther)
}

func (a *App) resetUserTOTP(w http.ResponseWriter, r *http.Request, u *User) {
	if u.Role != "admin" {
		http.Redirect(w, r, "/admin?msg="+urlq("只有管理员可以重置双因素"), http.StatusSeeOther)
		return
	}
	id, _ := strconv.ParseInt(r.FormValue("id"), 10, 64)
	if id <= 0 {
		http.Redirect(w, r, "/admin/users?msg="+urlq("用户不存在"), http.StatusSeeOther)
		return
	}
	_, _ = a.DB.Exec("UPDATE users SET totp_enabled=0,totp_secret='',totp_recovery='' WHERE id=?", id)
	_, _ = a.DB.Exec("DELETE FROM login_challenges WHERE uid=?", id)
	if id != u.ID {
		a.Auth.dropUser(id)
	}
	http.Redirect(w, r, "/admin/users?msg="+urlq("已重置该账号的 FreeOTP 绑定"), http.StatusSeeOther)
}
