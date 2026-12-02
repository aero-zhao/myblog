package main

import (
	"sort"
	"strconv"
	"strings"
)

// adminVisitGeoHTML 在后台访问统计页展示与前台访问地图同口径的地域汇总。
// 只使用公开页面 GET 200 的日志，不包含后台、接口和静态资源请求。
func adminVisitGeoHTML(geo visitMapData, days int) string {
	head := `<div class="adm-geo-head"><div><h2>地域分布</h2><p class="meta">与前台访问地图同口径：只统计公开页面 GET 200，排除 <b>/admin</b> 和 <b>/api</b>。时间范围跟随上方筛选，当前为近 ` + strconv.Itoa(days) + ` 天。</p></div><a class="mini" href="/visit-map" target="_blank" rel="noopener">查看前台地图</a></div>`
	if geo.Total == 0 {
		return `<section class="panel adm-geo">` + head + `<p class="vm-rank-empty">当前区间没有公开页面访问记录。</p></section>`
	}

	maxN := visitMapMax(geo)
	kpis := `<div class="vm-kpis adm-geo-kpis">` +
		`<div class="vm-kpi"><span>覆盖地区</span><b>` + strconv.Itoa(geo.Covered) + `<small>/ 34</small></b></div>` +
		`<div class="vm-kpi"><span>国内访问</span><b>` + strconv.Itoa(geo.Domestic) + `<small>次</small></b></div>` +
		`<div class="vm-kpi"><span>境外</span><b>` + strconv.Itoa(geo.Overseas) + `<small>次</small></b></div>` +
		`<div class="vm-kpi"><span>内网</span><b>` + strconv.Itoa(geo.Internal) + `<small>次</small></b></div>` +
		`</div>`
	meta := `<p class="meta adm-geo-meta">共 <b>` + strconv.Itoa(geo.Total) + `</b> 次公开页面访问`
	if geo.Unknown > 0 {
		meta += `，另有 <b>` + strconv.Itoa(geo.Unknown) + `</b> 次只到国家或无法识别的请求`
	}
	meta += `。更新于 ` + esc(geo.Updated.Format("15:04")) + `。</p>`

	mapHTML := `<div class="adm-geo-map"><div class="vm-page-canvas">` + visitMapSVG(geo, "zh", "vm-svg-admin") + `</div><div class="vm-scale adm-geo-scale"><span>少</span><i class="vm-l0"></i><i class="vm-l1"></i><i class="vm-l2"></i><i class="vm-l3"></i><i class="vm-l4"></i><span>多</span></div></div>`

	var countryRows strings.Builder
	for _, item := range geo.Countries {
		pct := 0
		if geo.Overseas > 0 {
			pct = item.Count * 100 / geo.Overseas
		}
		countryRows.WriteString(`<tr><td>` + esc(item.Name) + `</td><td><b>` + strconv.Itoa(item.Count) + `</b> 次</td><td class="meta">` + strconv.Itoa(pct) + `%</td></tr>`)
	}
	if countryRows.Len() == 0 {
		countryRows.WriteString(`<tr><td colspan="3">暂无境外访问</td></tr>`)
	}
	countries := `<div class="adm-geo-countries"><h3>境外访问来源</h3><p class="meta">按国家/地区汇总，共 <b>` + strconv.Itoa(len(geo.Countries)) + `</b> 个；按次数从高到低。</p><div class="adm-geo-scroll"><table class="tbl"><thead><tr><th>国家/地区</th><th>次数</th><th>占境外</th></tr></thead><tbody>` + countryRows.String() + `</tbody></table></div></div>`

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
		provinceRows.WriteString(`<div class="vm-region` + zero + `"><span>` + esc(name) + `</span><div class="vm-region-bar"><i style="width:` + strconv.Itoa(width) + `%"></i></div><b>` + strconv.Itoa(n) + `</b></div>`)
	}

	layout := `<div class="adm-geo-layout">` + mapHTML + countries + `</div>`
	provinces := `<div class="adm-geo-provinces"><h3>国内访问地区</h3><p class="meta">全部 34 个省级地区，未访问地区保留 0 次；按访问次数排序。</p><div class="vm-region-grid adm-geo-regions">` + provinceRows.String() + `</div></div>`

	return `<section class="panel adm-geo">` + head + kpis + meta + layout + provinces + `</section>`
}
