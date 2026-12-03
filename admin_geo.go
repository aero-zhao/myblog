package main

import (
	"sort"
	"strconv"
	"strings"
)

// adminVisitGeoHTML 在后台访问统计页展示与前台访问地图同口径的地域汇总。
// 只使用公开页面 GET 200 的日志，不包含后台、接口和静态资源请求。
func adminVisitGeoHTML(geo visitMapData, days int, langs ...string) string {
	lang := ""
	if len(langs) > 0 {
		lang = langs[0]
	}
	head := `<div class="adm-geo-head"><div><h2>` + esc(tr(lang, "地域分布", "Regions")) + `</h2><p class="meta">` + esc(tr(lang, "与前台访问地图同口径：只统计公开页面 GET 200，排除", "Same basis as the public visitor map: public GET 200 pages only, excluding")) + ` <b>/admin</b> ` + esc(tr(lang, "和", "and")) + ` <b>/api</b>` + esc(tr(lang, "。时间范围跟随上方筛选，当前为近 ", ". The range follows the filter above; currently the last ")) + strconv.Itoa(days) + esc(tr(lang, " 天。", " days.")) + `</p></div><a class="mini" href="/visit-map" target="_blank" rel="noopener">` + esc(tr(lang, "查看前台地图", "View visitor map")) + `</a></div>`
	if geo.Total == 0 {
		return `<section class="panel adm-geo">` + head + `<p class="vm-rank-empty">` + esc(tr(lang, "当前区间没有公开页面访问记录。", "No public page visits in this range.")) + `</p></section>`
	}

	maxN := visitMapMax(geo)
	unit := `<small>` + esc(tr(lang, "次", "views")) + `</small>`
	kpis := `<div class="vm-kpis adm-geo-kpis">` +
		`<div class="vm-kpi"><span>` + esc(tr(lang, "覆盖地区", "Regions")) + `</span><b>` + strconv.Itoa(geo.Covered) + `<small>/ 34</small></b></div>` +
		`<div class="vm-kpi"><span>` + esc(tr(lang, "国内访问", "Domestic")) + `</span><b>` + strconv.Itoa(geo.Domestic) + unit + `</b></div>` +
		`<div class="vm-kpi"><span>` + esc(tr(lang, "境外", "Overseas")) + `</span><b>` + strconv.Itoa(geo.Overseas) + unit + `</b></div>` +
		`<div class="vm-kpi"><span>` + esc(tr(lang, "内网", "Internal")) + `</span><b>` + strconv.Itoa(geo.Internal) + unit + `</b></div>` +
		`</div>`
	meta := `<p class="meta adm-geo-meta">` + esc(tr(lang, "共", "Total")) + ` <b>` + strconv.Itoa(geo.Total) + `</b> ` + esc(tr(lang, "次公开页面访问", "public page views")) + ``
	if geo.Unknown > 0 {
		meta += esc(tr(lang, "，另有", "; plus")) + ` <b>` + strconv.Itoa(geo.Unknown) + `</b> ` + esc(tr(lang, "次只到国家或无法识别的请求", "requests with country-only or unknown regions"))
	}
	meta += esc(tr(lang, "。更新于 ", ". Updated at ")) + esc(geo.Updated.Format("15:04")) + `。</p>`

	mapHTML := `<div class="adm-geo-map"><div class="vm-page-canvas">` + visitMapSVG(geo, lang, "vm-svg-admin") + `</div><div class="vm-scale adm-geo-scale"><span>` + esc(tr(lang, "少", "Less")) + `</span><i class="vm-l0"></i><i class="vm-l1"></i><i class="vm-l2"></i><i class="vm-l3"></i><i class="vm-l4"></i><span>` + esc(tr(lang, "多", "More")) + `</span></div></div>`

	var countryRows strings.Builder
	for _, item := range geo.Countries {
		pct := 0
		if geo.Overseas > 0 {
			pct = item.Count * 100 / geo.Overseas
		}
		countryRows.WriteString(`<tr><td>` + esc(placeName(lang, item.Name)) + `</td><td><b>` + strconv.Itoa(item.Count) + `</b> ` + esc(tr(lang, "次", "views")) + `</td><td class="meta">` + strconv.Itoa(pct) + `%</td></tr>`)
	}
	if countryRows.Len() == 0 {
		countryRows.WriteString(`<tr><td colspan="3">` + esc(tr(lang, "暂无境外访问", "No overseas visits")) + `</td></tr>`)
	}
	countries := `<div class="adm-geo-countries"><h3>` + esc(tr(lang, "境外访问来源", "Overseas sources")) + `</h3><p class="meta">` + esc(tr(lang, "按国家/地区汇总，共 ", "By country/region, ")) + `<b>` + strconv.Itoa(len(geo.Countries)) + `</b> ` + esc(tr(lang, "个；按次数从高到低。", "total; sorted by views.")) + `</p><div class="adm-geo-scroll"><table class="tbl"><thead><tr><th>` + esc(tr(lang, "国家/地区", "Country/Region")) + `</th><th>` + esc(tr(lang, "次数", "Views")) + `</th><th>` + esc(tr(lang, "占境外", "Share")) + `</th></tr></thead><tbody>` + countryRows.String() + `</tbody></table></div></div>`

	names := make([]string, 0, len(chinaMapShapes))
	for _, s := range chinaMapShapes {
		if !s.Line {
			names = append(names, s.Name)
		}
	}
	order := make([]int, len(names))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(i, j int) bool {
		a, b := names[order[i]], names[order[j]]
		na, nb := geo.Provinces[a], geo.Provinces[b]
		if na != nb {
			return na > nb
		}
		return order[i] < order[j]
	})
	var provinceRows strings.Builder
	for _, idx := range order {
		name := names[idx]
		n := geo.Provinces[name]
		width := 0
		zero := ""
		if n > 0 {
			width = n * 100 / maxN
			if width < 4 {
				width = 4
			}
		} else {
			zero = " is-zero"
		}
		provinceRows.WriteString(`<div class="vm-region` + zero + `"><span>` + esc(placeName(lang, name)) + `</span><div class="vm-region-bar"><i style="width:` + strconv.Itoa(width) + `%"></i></div><b>` + strconv.Itoa(n) + `</b></div>`)
	}

	layout := `<div class="adm-geo-layout">` + mapHTML + countries + `</div>`
	provinces := `<div class="adm-geo-provinces"><h3>` + esc(tr(lang, "国内访问地区", "Domestic regions")) + `</h3><p class="meta">` + esc(tr(lang, "全部 34 个省级地区，未访问地区保留 0 次；按访问次数排序。", "All 34 provincial regions; unvisited regions stay at 0 and rows are sorted by views.")) + `</p><div class="vm-region-grid adm-geo-regions">` + provinceRows.String() + `</div></div>`

	return `<section class="panel adm-geo">` + head + kpis + meta + layout + provinces + `</section>`
}
