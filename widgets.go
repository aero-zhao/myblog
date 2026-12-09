package main

import (
	"encoding/json"
	"io"
	"log"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ---------- 日历 ----------

var monthNamesEN = [...]string{"January", "February", "March", "April", "May", "June", "July", "August", "September", "October", "November", "December"}

// calendarHTML 渲染当前月份的日历，今天高亮。纯服务端渲染，不依赖脚本。
func calendarHTML(lang string) string {
	now := time.Now()
	y, m, d := now.Date()
	first := time.Date(y, m, 1, 0, 0, 0, 0, now.Location())
	daysInMonth := time.Date(y, m+1, 0, 0, 0, 0, 0, now.Location()).Day()
	offset := int(first.Weekday()) // 周日为 0，按周日开头排版

	weekCN := []string{"日", "一", "二", "三", "四", "五", "六"}
	weekEN := []string{"S", "M", "T", "W", "T", "F", "S"}
	week := weekCN
	title := strconv.Itoa(y) + " 年 " + strconv.Itoa(int(m)) + " 月"
	if lang == "en" {
		week = weekEN
		title = monthNamesEN[int(m)-1] + " " + strconv.Itoa(y)
	}

	var b strings.Builder
	b.WriteString(`<div class="wcal"><div class="wcal-h"><b>` + esc(title) + `</b><span>` + esc(tr(lang, "今天", "Today")) + ` `)
	if lang == "en" {
		b.WriteString(esc(now.Format("Jan 2")))
	} else {
		b.WriteString(esc(strconv.Itoa(d) + " 日 " + "周" + weekCN[int(now.Weekday())]))
	}
	b.WriteString(`</span></div><div class="wcal-grid">`)
	for _, w := range week {
		b.WriteString(`<span class="wcal-w">` + esc(w) + `</span>`)
	}
	for i := 0; i < offset; i++ {
		b.WriteString(`<span class="wcal-d is-empty"></span>`)
	}
	for day := 1; day <= daysInMonth; day++ {
		cls := "wcal-d"
		if day == d {
			cls += " is-today"
		}
		// 周末用弱化色区分，视觉上更容易定位。
		if (offset+day-1)%7 == 0 || (offset+day-1)%7 == 6 {
			cls += " is-weekend"
		}
		b.WriteString(`<span class="` + cls + `">` + strconv.Itoa(day) + `</span>`)
	}
	b.WriteString(`</div></div>`)
	return b.String()
}

// ---------- 天气 ----------

type weatherDay struct {
	Date string  `json:"date"`
	Code int     `json:"code"`
	Max  float64 `json:"max"`
	Min  float64 `json:"min"`
}

type weatherSnap struct {
	City    string       `json:"city"`
	Temp    float64      `json:"temp"`
	Code    int          `json:"code"`
	Updated string       `json:"updated"`
	Days    []weatherDay `json:"days"`
	At      int64        `json:"at"` // 抓取时间（Unix 秒）
}

var (
	wxMu    sync.Mutex
	wxCache *weatherSnap
	wxPath  string
	wxTried time.Time
)

const (
	weatherTTL     = 30 * time.Minute // 数据缓存时长
	weatherRetry   = 5 * time.Minute  // 抓取失败后的冷却，避免每次请求都打接口
	weatherTimeout = 5 * time.Second
)

// weatherSnapshot 返回缓存里的天气，过期则抓取一次；抓取失败时回退到旧数据。
func (a *App) weatherSnapshot(st Settings) *weatherSnap {
	if st["weather_on"] != "1" {
		return nil
	}
	lat, lon := weatherCoord(st)
	city := strings.TrimSpace(st["weather_city"])
	if city == "" {
		city = "北京"
	}
	cacheFile := filepath.Join(a.Cfg.BaseDir, "data", "weather.json")

	wxMu.Lock()
	defer wxMu.Unlock()

	if wxCache == nil || wxPath != cacheFile {
		wxCache = readWeatherFile(cacheFile)
		wxPath = cacheFile
	}
	if wxCache != nil && wxCache.City == city && time.Since(time.Unix(wxCache.At, 0)) < weatherTTL {
		return wxCache
	}
	if time.Since(wxTried) < weatherRetry {
		return wxCache
	}
	wxTried = time.Now()
	fresh, err := fetchWeather(lat, lon, city)
	if err != nil {
		log.Printf("weather: 抓取失败: %v", err)
		return wxCache
	}
	wxCache = fresh
	writeWeatherFile(cacheFile, fresh)
	return wxCache
}

func weatherCoord(st Settings) (string, string) {
	lat := strings.TrimSpace(st["weather_lat"])
	lon := strings.TrimSpace(st["weather_lon"])
	if _, err := strconv.ParseFloat(lat, 64); err != nil || lat == "" {
		lat = "39.9042"
	}
	if _, err := strconv.ParseFloat(lon, 64); err != nil || lon == "" {
		lon = "116.4074"
	}
	return lat, lon
}

func readWeatherFile(path string) *weatherSnap {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var s weatherSnap
	if json.Unmarshal(raw, &s) != nil || s.At == 0 {
		return nil
	}
	return &s
}

func writeWeatherFile(path string, s *weatherSnap) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return
	}
	raw, err := json.Marshal(s)
	if err != nil {
		return
	}
	if err := os.WriteFile(path, raw, 0o644); err != nil {
		log.Printf("weather: 写缓存失败: %v", err)
	}
}

func fetchWeather(lat, lon, city string) (*weatherSnap, error) {
	url := "https://api.open-meteo.com/v1/forecast?latitude=" + lat + "&longitude=" + lon +
		"&current=temperature_2m,weather_code&daily=weather_code,temperature_2m_max,temperature_2m_min" +
		"&timezone=Asia%2FShanghai&forecast_days=3"
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "myblog/"+appVersion)
	client := &http.Client{Timeout: weatherTimeout}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != 200 {
		return nil, errUnexpectedStatus(resp.StatusCode)
	}
	var payload struct {
		Current struct {
			Time        string  `json:"time"`
			Temperature float64 `json:"temperature_2m"`
			WeatherCode int     `json:"weather_code"`
		} `json:"current"`
		Daily struct {
			Time []string  `json:"time"`
			Code []int     `json:"weather_code"`
			Max  []float64 `json:"temperature_2m_max"`
			Min  []float64 `json:"temperature_2m_min"`
		} `json:"daily"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, err
	}
	s := &weatherSnap{
		City:    city,
		Temp:    payload.Current.Temperature,
		Code:    payload.Current.WeatherCode,
		Updated: clockHM(payload.Current.Time),
		At:      time.Now().Unix(),
	}
	for i := range payload.Daily.Time {
		if i >= len(payload.Daily.Code) || i >= len(payload.Daily.Max) || i >= len(payload.Daily.Min) {
			break
		}
		s.Days = append(s.Days, weatherDay{
			Date: payload.Daily.Time[i],
			Code: payload.Daily.Code[i],
			Max:  payload.Daily.Max[i],
			Min:  payload.Daily.Min[i],
		})
	}
	if len(s.Days) == 0 {
		return nil, errUnexpectedStatus(0)
	}
	return s, nil
}

type statusError int

func (e statusError) Error() string { return "weather: unexpected status " + strconv.Itoa(int(e)) }

func errUnexpectedStatus(code int) error { return statusError(code) }

// clockHM 把 "2026-12-09T17:15" 截成 "17:15"。
func clockHM(s string) string {
	if i := strings.IndexByte(s, 'T'); i >= 0 && len(s) >= i+6 {
		return s[i+1 : i+6]
	}
	return s
}

// weatherText 把 WMO 天气代码翻译成文案与图标。
func weatherText(code int, lang string) (string, string) {
	type item struct{ icon, cn, en string }
	var it item
	switch code {
	case 0:
		it = item{"☀️", "晴", "Clear"}
	case 1:
		it = item{"🌤️", "少云", "Mostly clear"}
	case 2:
		it = item{"⛅", "多云", "Partly cloudy"}
	case 3:
		it = item{"☁️", "阴", "Overcast"}
	case 45, 48:
		it = item{"🌫️", "雾", "Fog"}
	case 51, 53, 55:
		it = item{"🌦️", "毛毛雨", "Drizzle"}
	case 56, 57, 66, 67:
		it = item{"🌧️", "冻雨", "Freezing rain"}
	case 61, 63:
		it = item{"🌧️", "小雨", "Light rain"}
	case 65:
		it = item{"🌧️", "大雨", "Heavy rain"}
	case 71, 73:
		it = item{"🌨️", "小雪", "Light snow"}
	case 75:
		it = item{"❄️", "大雪", "Heavy snow"}
	case 77:
		it = item{"🌨️", "米雪", "Snow grains"}
	case 80, 81, 82:
		it = item{"🌦️", "阵雨", "Showers"}
	case 85, 86:
		it = item{"🌨️", "阵雪", "Snow showers"}
	case 95:
		it = item{"⛈️", "雷阵雨", "Thunderstorm"}
	case 96, 99:
		it = item{"⛈️", "雷暴冰雹", "Thunderstorm with hail"}
	default:
		it = item{"🌡️", "未知", "Unknown"}
	}
	if lang == "en" {
		return it.icon, it.en
	}
	return it.icon, it.cn
}

func tempText(v float64) string {
	return strconv.Itoa(int(math.Round(v))) + "°"
}

// cityNameEN 给常见城市一个英文名，避免英文界面里出现中文地名。
var cityNameEN = map[string]string{
	"北京": "Beijing", "上海": "Shanghai", "广州": "Guangzhou", "深圳": "Shenzhen",
	"杭州": "Hangzhou", "成都": "Chengdu", "武汉": "Wuhan", "西安": "Xi'an",
	"南京": "Nanjing", "重庆": "Chongqing", "天津": "Tianjin", "苏州": "Suzhou",
	"长沙": "Changsha", "郑州": "Zhengzhou", "青岛": "Qingdao", "大连": "Dalian",
	"厦门": "Xiamen", "福州": "Fuzhou", "济南": "Jinan", "沈阳": "Shenyang",
	"哈尔滨": "Harbin", "昆明": "Kunming", "贵阳": "Guiyang", "南宁": "Nanning",
	"合肥": "Hefei", "石家庄": "Shijiazhuang", "太原": "Taiyuan", "兰州": "Lanzhou",
	"乌鲁木齐": "Urumqi", "拉萨": "Lhasa", "海口": "Haikou", "三亚": "Sanya",
	"香港": "Hong Kong", "澳门": "Macau", "台北": "Taipei",
}

func cityLabel(city, lang string) string {
	if lang != "en" {
		return city
	}
	if en, ok := cityNameEN[city]; ok {
		return en
	}
	return city
}

// weatherHTML 渲染右侧天气卡片；关闭或没有数据时返回空串。
func (a *App) weatherHTML(st Settings, lang string) string {
	s := a.weatherSnapshot(st)
	if s == nil {
		return ""
	}
	icon, text := weatherText(s.Code, lang)
	var b strings.Builder
	b.WriteString(`<section class="widget wwx"><h3>` + esc(tr(lang, "天气", "Weather")) + ` <span class="wsub">` + esc(cityLabel(s.City, lang)) + `</span></h3>`)
	b.WriteString(`<div class="wnow"><span class="wnow-ic">` + icon + `</span><div class="wnow-t"><b>` + esc(tempText(s.Temp)) + `</b><span>` + esc(text) + `</span></div></div>`)
	if len(s.Days) > 0 {
		labels := []string{tr(lang, "今天", "Today"), tr(lang, "明天", "Tomorrow"), tr(lang, "后天", "Day after")}
		b.WriteString(`<div class="wdays">`)
		for i, d := range s.Days {
			if i > 2 {
				break
			}
			ic, _ := weatherText(d.Code, lang)
			label := labels[i]
			if i >= len(labels) {
				label = d.Date
			}
			b.WriteString(`<div class="wday"><span>` + esc(label) + `</span><i>` + ic + `</i><b>` + esc(tempText(d.Max)) + `<em>` + esc(tempText(d.Min)) + `</em></b></div>`)
		}
		b.WriteString(`</div>`)
	}
	meta := tr(lang, "更新 ", "Updated ")
	if s.Updated != "" {
		meta += s.Updated
	}
	b.WriteString(`<p class="wmeta">` + esc(meta) + ` · Open-Meteo</p></section>`)
	return b.String()
}
