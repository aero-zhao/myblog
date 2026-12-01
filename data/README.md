# 离线 IP 归属地数据

- `ip2region_v4.xdb`：IPv4 离线归属地库，供留言板和访问地图识别 IP 省份/城市/运营商。
- 来源：https://github.com/lionsoul2014/ip2region/blob/master/data/ip2region_v4.xdb
- 下载日期：2026-12-01
- 许可证：Apache-2.0，见 `ip2region-LICENSE.md`。
- 文件通过 `geolocation.go` 的 `//go:embed` 编进二进制，作为兜底库。
- 运行时优先加载外部库 `data/ipdb/ip2region_v4.xdb`；不存在、损坏或校验失败时自动回退内置库。外部库可在后台“站点 → IP 地址库”在线更新、上传、回滚或恢复内置，不需要重新编译发布。
- `data/ipdb/backup/` 保存最近 8 份替换前备份，备份文件不要手工删除正在使用的那份。
- 查询只对公网 IPv4 生效；内网地址显示“内网”，IPv6 暂不显示属地，避免误判。

## 中国省级访问地图

- `china-provinces.json`：全国省级轮廓，供左侧“访问地图”着色展示访问分布。
- 来源：https://geo.datav.aliyun.com/areas_v3/bound/100000_full.json
- 下载日期：2026-12-01
- `china_map.go` 由该文件经等经纬度投影和 Douglas-Peucker 简化生成，只保留展示所需的省级路径，不参与导航、测距或行政边界判定。
