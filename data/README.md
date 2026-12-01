# 离线 IP 归属地数据

- `ip2region_v4.xdb`：IPv4 离线归属地库，供留言板自动识别 IP 省份/城市/运营商。
- 来源：https://github.com/lionsoul2014/ip2region/blob/master/data/ip2region_v4.xdb
- 下载日期：2026-12-01
- 许可证：Apache-2.0，见 `ip2region-LICENSE.md`。
- 文件通过 `geolocation.go` 的 `//go:embed` 编进二进制；升级数据文件后需要重新构建发布包。
- 查询只对公网 IPv4 生效；内网地址显示“内网”，IPv6 暂不显示属地，避免误判。
