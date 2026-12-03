package main

import (
	_ "embed"
	"log"
	"net"
	"strings"
)

// ip2region v4 离线库，数据来源：
// https://github.com/lionsoul2014/ip2region/blob/master/data/ip2region_v4.xdb
// Apache-2.0 License，见 data/README.md。
//
//go:embed data/ip2region_v4.xdb
var ip2regionV4Data []byte

// lookupIPRegion 返回 ip2region 的原始区域串（国家|省份|城市|运营商|国家码）。
// 内网地址返回“内网”；IPv6 和查询失败返回空串，后台按未知处理。
func lookupIPRegion(raw string) string {
	ip := parseClientIP(raw)
	if ip == nil {
		return ""
	}
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsUnspecified() {
		return "内网"
	}
	if ip.To4() == nil {
		// 当前只内置 IPv4 库，IPv6 不猜测位置。
		return ""
	}
	region, ok := lookupIPDB(ip.String())
	if !ok {
		return ""
	}
	return region
}

func parseClientIP(raw string) net.IP {
	s := strings.TrimSpace(raw)
	if s == "" {
		return nil
	}
	if host, _, err := net.SplitHostPort(s); err == nil {
		s = host
	}
	ip := net.ParseIP(s)
	if ip == nil {
		return nil
	}
	if v4 := ip.To4(); v4 != nil {
		return v4
	}
	return ip
}

type ipRegionParts struct {
	Country  string
	Province string
	City     string
	ISP      string
	ISOCode  string
}

func splitIPRegion(raw string) ipRegionParts {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "内网" {
		return ipRegionParts{}
	}
	fields := strings.Split(raw, "|")
	for i := range fields {
		fields[i] = cleanRegionField(fields[i])
	}
	if len(fields) < 3 {
		return ipRegionParts{}
	}
	// 新格式：国家|省份|城市|ISP|国家码；旧格式：国家|区域|省份|城市|ISP。
	if len(fields) >= 5 && !isISOCountryCode(fields[4]) {
		return ipRegionParts{Country: fields[0], Province: fields[2], City: fields[3], ISP: fields[4]}
	}
	parts := ipRegionParts{Country: fields[0], Province: fields[1], City: fields[2]}
	if len(fields) >= 4 {
		parts.ISP = fields[3]
	}
	if len(fields) >= 5 && isISOCountryCode(fields[4]) {
		parts.ISOCode = strings.ToUpper(fields[4])
	}
	return parts
}

func cleanRegionField(s string) string {
	s = strings.TrimSpace(s)
	if s == "0" || strings.EqualFold(s, "null") {
		return ""
	}
	return s
}

func isISOCountryCode(s string) bool {
	if len(s) != 2 {
		return false
	}
	for _, r := range s {
		if (r < 'A' || r > 'Z') && (r < 'a' || r > 'z') {
			return false
		}
	}
	return true
}

func trimRegionSuffix(s string) string {
	for _, suffix := range []string{
		"维吾尔自治区", "壮族自治区", "回族自治区", "特别行政区", "自治区", "省", "市",
	} {
		if strings.HasSuffix(s, suffix) && len(s) > len([]rune(suffix)) {
			return strings.TrimSuffix(s, suffix)
		}
	}
	return s
}

func regionCountryKey(p ipRegionParts) string {
	return strings.ToLower(strings.TrimSpace(p.Country))
}

func countryDisplay(p ipRegionParts) string {
	if name, ok := map[string]string{
		"CN": "中国", "US": "美国", "GB": "英国", "JP": "日本", "KR": "韩国",
		"SG": "新加坡", "DE": "德国", "FR": "法国", "CA": "加拿大", "AU": "澳大利亚",
		"RU": "俄罗斯", "IN": "印度", "BR": "巴西", "NL": "荷兰", "CH": "瑞士",
		"SE": "瑞典", "IT": "意大利", "ES": "西班牙", "NZ": "新西兰", "MY": "马来西亚",
		"TH": "泰国", "VN": "越南", "PH": "菲律宾", "ID": "印度尼西亚",
		"BE": "比利时", "IR": "伊朗", "AR": "阿根廷", "IL": "以色列", "MN": "蒙古", "SC": "塞舌尔",
		"AE": "阿联酋", "SA": "沙特阿拉伯", "TR": "土耳其", "ZA": "南非", "EG": "埃及",
		"MX": "墨西哥", "CL": "智利", "PE": "秘鲁", "CO": "哥伦比亚", "PL": "波兰",
		"AT": "奥地利", "IE": "爱尔兰", "DK": "丹麦", "NO": "挪威", "FI": "芬兰",
		"PT": "葡萄牙", "GR": "希腊", "CZ": "捷克", "HU": "匈牙利", "RO": "罗马尼亚",
		"UA": "乌克兰", "PK": "巴基斯坦", "BD": "孟加拉国", "LK": "斯里兰卡",
		"NP": "尼泊尔", "KH": "柬埔寨", "MM": "缅甸", "LA": "老挝", "BN": "文莱",
		"LT": "立陶宛", "EE": "爱沙尼亚", "LV": "拉脱维亚", "BY": "白俄罗斯", "MD": "摩尔多瓦",
		"RS": "塞尔维亚", "HR": "克罗地亚", "SI": "斯洛文尼亚", "SK": "斯洛伐克", "BG": "保加利亚",
		"GE": "格鲁吉亚", "AM": "亚美尼亚", "AZ": "阿塞拜疆", "KZ": "哈萨克斯坦", "UZ": "乌兹别克斯坦",
	}[p.ISOCode]; ok {
		return name
	}
	return p.Country
}

func isChinaRegion(p ipRegionParts) bool {
	switch regionCountryKey(p) {
	case "中国", "china", "cn", "中华人民共和国":
		return true
	}
	return false
}

// publicIPRegion 只显示省级/国家级别，避免在公开留言中暴露过细位置。
func publicIPRegion(raw string) string {
	if strings.TrimSpace(raw) == "内网" {
		return "内网"
	}
	p := splitIPRegion(raw)
	if p.Country == "" && p.Province == "" && p.City == "" {
		return ""
	}
	if isChinaRegion(p) {
		if p.Province != "" {
			return trimRegionSuffix(p.Province)
		}
		if p.City != "" {
			return trimRegionSuffix(p.City)
		}
		return "中国"
	}
	if p.Country != "" {
		return countryDisplay(p)
	}
	if p.Province != "" {
		return trimRegionSuffix(p.Province)
	}
	return trimRegionSuffix(p.City)
}

// adminIPRegion 给后台显示省/市/运营商，保留足够排障信息。
func adminIPRegion(raw string) string {
	return adminIPRegionText(raw, true)
}

func adminIPRegionLang(raw, lang string) string {
	return adminIPRegionTextLang(raw, true, lang)
}

// adminIPRegionCity 给列表类表格使用，只保留国家/省/市，避免运营商撑宽列宽。
func adminIPRegionCity(raw string) string {
	return adminIPRegionText(raw, false)
}

func adminIPRegionCityLang(raw, lang string) string {
	return adminIPRegionTextLang(raw, false, lang)
}

func adminIPRegionText(raw string, withISP bool) string {
	return adminIPRegionTextLang(raw, withISP, "")
}

func adminIPRegionTextLang(raw string, withISP bool, lang string) string {
	if strings.TrimSpace(raw) == "内网" {
		return tr(lang, "内网", "Internal")
	}
	p := splitIPRegion(raw)
	var locality []string
	if isChinaRegion(p) {
		if p.Province != "" {
			locality = append(locality, placeName(lang, trimRegionSuffix(p.Province)))
		}
		city := placeName(lang, trimRegionSuffix(p.City))
		if city != "" && city != placeName(lang, trimRegionSuffix(p.Province)) && !(lang == "en" && hasHan(city)) {
			locality = append(locality, city)
		}
	} else {
		if p.Country != "" {
			country := placeName(lang, countryDisplay(p))
			if lang == "en" && hasHan(country) {
				country = "Other"
			}
			locality = append(locality, country)
		}
		if p.Province != "" {
			province := placeName(lang, trimRegionSuffix(p.Province))
			if !(lang == "en" && hasHan(province)) {
				locality = append(locality, province)
			}
		}
		city := placeName(lang, trimRegionSuffix(p.City))
		if city != "" && city != placeName(lang, trimRegionSuffix(p.Province)) && !(lang == "en" && hasHan(city)) {
			locality = append(locality, city)
		}
	}
	out := strings.Join(locality, " · ")
	if out == "" {
		out = tr(lang, "未知", "Unknown")
	}
	if withISP && p.ISP != "" {
		isp := placeName(lang, p.ISP)
		if !(lang == "en" && hasHan(isp)) {
			out += " · " + isp
		}
	}
	return out
}

// backfillGuestbookRegions 对升级前已有留言的 IP 做一次离线归属地回填。
// 已有属地或空 IP 的记录不重复处理。
func (a *App) backfillGuestbookRegions() {
	rows, err := a.DB.Query("SELECT id,ip FROM guestbook WHERE ip_region='' AND ip<>''")
	if err != nil {
		log.Printf("留言属地回填查询失败: %v", err)
		return
	}
	type pending struct {
		id     int64
		region string
	}
	var items []pending
	for rows.Next() {
		var id int64
		var ip string
		if rows.Scan(&id, &ip) == nil {
			items = append(items, pending{id: id, region: lookupIPRegion(ip)})
		}
	}
	rows.Close()
	n := 0
	for _, item := range items {
		if item.region == "" {
			continue
		}
		if _, err := a.DB.Exec("UPDATE guestbook SET ip_region=? WHERE id=? AND ip_region=''", item.region, item.id); err == nil {
			n++
		}
	}
	if n > 0 {
		log.Printf("已回填 %d 条留言属地", n)
	}
}
