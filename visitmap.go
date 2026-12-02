package main

import (
	"log"
	"sort"
	"strings"
	"time"
)

const visitMapDays = 30

type visitMapRank struct {
	Name  string
	Count int
}

type visitMapData struct {
	Days      int
	Total     int
	Domestic  int
	Overseas  int
	Internal  int
	Unknown   int
	Covered   int
	Provinces map[string]int
	Top       []visitMapRank
	Countries []visitMapRank
	Updated   time.Time
}

// chinaProvinceName 把 IP 库里的省市字段规范成地图用的省级短名。
// 返回空串表示不是中国大陆/港澳台，或无法判断。
func chinaProvinceName(raw string) string {
	if strings.TrimSpace(raw) == "内网" {
		return ""
	}
	p := splitIPRegion(raw)
	if !isChinaRegion(p) {
		return ""
	}
	name := trimRegionSuffix(p.Province)
	if name == "" {
		name = trimRegionSuffix(p.City)
	}
	if _, ok := visitMapProvinceSet[name]; ok {
		return name
	}
	return ""
}

var visitMapProvinceSet = map[string]bool{
	"北京": true, "天津": true, "河北": true, "山西": true, "内蒙古": true,
	"辽宁": true, "吉林": true, "黑龙江": true, "上海": true, "江苏": true,
	"浙江": true, "安徽": true, "福建": true, "江西": true, "山东": true,
	"河南": true, "湖北": true, "湖南": true, "广东": true, "广西": true,
	"海南": true, "重庆": true, "四川": true, "贵州": true, "云南": true,
	"西藏": true, "陕西": true, "甘肃": true, "青海": true, "宁夏": true,
	"新疆": true, "台湾": true, "香港": true, "澳门": true,
}

func (a *App) buildVisitMap() visitMapData {
	return a.buildVisitMapForDays(visitMapDays)
}

// buildVisitMapForDays 按指定天数统计地域分布，供前台 30 天地图和后台自定义区间共用。
func (a *App) buildVisitMapForDays(days int) visitMapData {
	if days < 1 {
		days = 1
	}
	d := visitMapData{
		Days:      days,
		Provinces: make(map[string]int),
		Updated:   time.Now(),
	}
	if a.DB == nil {
		return d
	}
	countryCounts := map[string]int{}
	cut := time.Now().AddDate(0, 0, -days).Format("2006-01-02 15:04")
	rows, err := a.DB.Query(`
		SELECT ip, COUNT(*) AS n FROM access_log
		WHERE created_at>=? AND ip<>'' AND method='GET' AND status=200
		  AND path NOT LIKE '/admin%' AND path NOT LIKE '/api/%'
		GROUP BY ip`, cut)
	if err != nil {
		log.Printf("访问地图统计失败: %v", err)
		return d
	}
	defer rows.Close()
	for rows.Next() {
		var ip string
		var n int
		if rows.Scan(&ip, &n) != nil {
			continue
		}
		d.Total += n
		region := lookupIPRegion(ip)
		if region == "内网" {
			d.Internal += n
			continue
		}
		if name := chinaProvinceName(region); name != "" {
			d.Domestic += n
			d.Provinces[name] += n
			continue
		}
		p := splitIPRegion(region)
		if isChinaRegion(p) {
			// 只到国家、没有可识别省级字段的国内请求，不硬塞进“境外”。
			d.Unknown += n
			continue
		}
		if p.Country != "" || p.Province != "" || p.City != "" {
			d.Overseas += n
			name := countryDisplay(p)
			if name == "" {
				name = "未识别"
			}
			countryCounts[name] += n
			continue
		}
		d.Unknown += n
	}
	d.Covered = len(d.Provinces)
	for name, n := range d.Provinces {
		d.Top = append(d.Top, visitMapRank{Name: name, Count: n})
	}
	sort.Slice(d.Top, func(i, j int) bool {
		if d.Top[i].Count != d.Top[j].Count {
			return d.Top[i].Count > d.Top[j].Count
		}
		return d.Top[i].Name < d.Top[j].Name
	})
	for name, n := range countryCounts {
		d.Countries = append(d.Countries, visitMapRank{Name: name, Count: n})
	}
	sort.Slice(d.Countries, func(i, j int) bool {
		if d.Countries[i].Count != d.Countries[j].Count {
			return d.Countries[i].Count > d.Countries[j].Count
		}
		return d.Countries[i].Name < d.Countries[j].Name
	})
	return d
}

// visitMapSnapshot 对统计结果做 5 分钟缓存，避免每个页面都扫描访问日志和查 IP 库。
func (a *App) visitMapSnapshot() visitMapData {
	a.visitMapMu.Lock()
	if !a.visitMapAt.IsZero() && time.Since(a.visitMapAt) < 5*time.Minute {
		d := a.visitMapCache
		a.visitMapMu.Unlock()
		return d
	}
	a.visitMapMu.Unlock()

	d := a.buildVisitMap()

	a.visitMapMu.Lock()
	a.visitMapCache = d
	a.visitMapAt = time.Now()
	a.visitMapMu.Unlock()
	return d
}
