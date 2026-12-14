# 主题开发规范（Theme Package Spec）

适用版本：**Go 2.19.4**（2026-12-14）　｜　站点：https://aerozhao.com

主题包（Theme Package）是一个 zip，站长在「后台 → 主题包」上传后即可启用。它不改模板、不执行脚本，只通过 **CSS 变量覆盖 + 附加样式 + 版式枚举** 影响前台，所以可以自由 DIY，同时不会把站点结构弄坏。

一句话理解：**内置主题管配色基线，主题包在同一套骨架上换皮，并决定背景、联系方式和反馈入口怎么排。**

---

## 1. 可以改什么，不能改什么

| | 内容 |
| --- | --- |
| 可以 | 颜色与阴影等 CSS 变量、卡片质感、圆角、字体（附加样式里写）、背景风格（六选一）、联系方式版式（三选一）、反馈入口版式（三选一）、自定义图片与字体、后台预览图 |
| 不可以 | 修改 HTML 模板、注入 JavaScript、替换页面结构、改变布局尺寸（如固定宽度、`position:fixed` 大区块）、引用外部 CDN 资源 |

设计原则：**只覆盖外观，不接管布局**。这样主题切换、后台升级、移动端适配都不会被主题包破坏。

---

## 2. 包结构

```
my-theme.zip
├── theme.json          必需，清单
├── theme.css           可选，附加样式（在 backgrounds.css / skins.css / kb.css 之后加载）
├── preview.png         可选，后台预览图（建议 16:9，≤ 400 KB）
└── assets/             可选，图片与字体
    ├── noise.png
    └── title.woff2
```

规则：

- 根目录必须有 `theme.json`，缺了直接拒绝安装。
- 允许的扩展名：`theme.json`、`theme.css`、`preview.png|jpg|webp`、`assets/` 下的 `png/jpg/jpeg/webp/svg/woff/woff2/css`。
- 上限：zip ≤ 3 MB，单文件解压 ≤ 2 MB，解压总量 ≤ 6 MB，文件数 ≤ 60。
- 不允许 `..`、绝对路径、反斜杠、目录嵌套跳转（防 zip slip）。

---

## 3. theme.json 字段

```json
{
  "schema": 1,
  "id": "aurora-glass",
  "name": "极光玻璃",
  "name_en": "Aurora Glass",
  "version": "1.0.0",
  "author": "your-name",
  "homepage": "https://aerozhao.com",
  "description": "半透明玻璃卡片 + 青紫极光，联系方式卡片化",
  "description_en": "Translucent glass panels with a teal-violet aurora",
  "base": "dark",
  "background": "scifi",
  "contact": "cards",
  "feedback": "dock",
  "tokens": {
    "--accent": "#5eead4",
    "--panel": "rgba(18,26,40,.72)",
    "--glow1": "rgba(94,234,212,.26)"
  }
}
```

| 字段 | 必填 | 说明 |
| --- | --- | --- |
| `schema` | 否 | 清单版本，当前为 `1`；大于程序支持的版本会被拒绝，默认 `1` |
| `id` | 是 | 主题唯一标识：小写字母开头，仅含小写字母、数字、连字符，2–32 位；同名上传需勾选「覆盖」 |
| `name` / `name_en` | 是 / 否 | 中文名与英文名，后台与英文界面显示；`name_en` 缺省时用 `name` |
| `version` | 否 | 主题自身版本号，默认 `1.0.0`，只用于展示 |
| `author` / `homepage` | 否 | 作者与主页，最多 60 / 200 字 |
| `description` / `description_en` | 否 | 一句话说明，最多 200 字；建议写清风格与适用场景 |
| `base` | 否 | 变量覆盖生效的内置主题：`dark`/`light`/`sepia`，默认 `dark`。启用主题包时会把站点默认主题切到它。旧值 `paper`（→`sepia`）、`night`（→`dark`）、`ocean`（→`dark`）仍被接受 |
| `background` | 否 | 启用时顺带切换的背景：`mesh`/`dusk`/`scifi`/`anime`/`tech`/`plain`；旧的 `aurora`（→`mesh`）、`biz`（→`plain`）仍被接受；留空则沿用站点当前背景 |
| `contact` | 否 | 联系方式版式：`inline`（默认，一行 · 分隔）/ `cards`（卡片）/ `stack`（两列清单） |
| `feedback` | 否 | 反馈入口版式：`drawer`（默认，右侧悬浮页签）/ `dock`（左下角圆角按钮）/ `plain`（只保留左侧导航入口） |
| `tokens` | 否 | CSS 变量覆盖，白名单见第 4 节；未知变量与非法值会被静默忽略 |

`base` 的作用：主题包的变量只在「该主题生效时」覆盖，所以访问者在前台右上角切到浅色/护眼主题时，仍使用内置配色，不会出现深色主题包套在浅色底上的割裂感。`theme.css` 里的样式则一直生效，请尽量用 `var(--xxx)` 取色。

---

## 4. CSS 变量白名单

只能用下列变量，其它变量（如 `--radius`、`--gap`）会被忽略，避免主题包顺手改掉布局。

| 分组 | 变量 |
| --- | --- |
| 底色 | `--bg` `--bg2` |
| 面板 | `--panel` `--panel2` |
| 描边 | `--line` `--line2` |
| 文字 | `--text` `--title` `--muted` |
| 强调 | `--accent` `--accent-ink` `--accent2` |
| 小标签 | `--chip-bg` `--chip-bd` `--tag-bg` `--tag-bd` |
| 代码与引用 | `--code-bg` `--quote-bg` |
| 状态 | `--ok` `--warn` `--warn-bg` `--warn-bd` `--danger` |
| 阴影 | `--shadow` |
| 左侧导航 | `--dock` `--dock-panel` `--dock-text` `--dock-muted` `--dock-line` |
| 背景光效 | `--b1` `--b2` `--b3` `--b4`（2.8.5 起；旧名 `--glow1` `--glow2` `--glow3` 仍作为 `--b1`～`--b3` 的回落值生效）`--grid` `--grid2` `--wash` `--topwash` `--vignette` |

值的安全限制：只允许 `#`、字母、数字、空格、`.` `,` `%` `/` `(` `)` `+` `-`，长度 ≤ 80；含 `url(`、`expression`、`javascript` 或 `{ } ;` 的值会被丢弃。颜色函数（`rgba(...)`）可以正常使用。

---

## 5. 版式枚举：联系方式与反馈

主题包通过 `<html>` 上的 data 属性生效，`theme.css` 与内置 `skins.css` 都用它们做选择器：

```html
<html data-theme="dark" data-bg="scifi"
      data-skin="aurora-glass"
      data-skin-contact="cards"
      data-skin-feedback="dock">
```

- `data-skin-contact`
  - `inline`：一行，`邮箱 xxx · QQ xxx`，默认
  - `cards`：每个联系方式一张卡，标签在上、值在下，自动换列
  - `stack`：两列清单，标签左、值右，虚线分隔
- `data-skin-feedback`
  - `drawer`：右侧贴边竖排页签，点开居中弹层，默认
  - `dock`：左下角圆角按钮，点开同一个弹层
  - `plain`：隐藏悬浮入口，只保留左侧导航里的「反馈建议」

想再细化，就在 `theme.css` 里写：

```css
html[data-skin-contact="cards"] .foot-item { border-radius: 14px; }
html[data-skin-feedback="dock"] .fb-tab { background: var(--accent); color: var(--accent-ink); }
```

---

## 6. theme.css 编写要求

1. **取色一律用变量**：`background: var(--panel)`，不要写死 `#161d2c`，否则切到浅色主题会瞎。
2. **作用域**：整站生效；需要只在本主题下生效时，用 `html[data-skin="你的id"]` 前缀。
3. **不要做的事**：
   - 不用 `@import` 或 `url(https://...)` 引外链（离线部署会挂）；
   - 不改布局尺寸（宽高、`position:fixed` 的整块面板、`z-index` 覆盖弹层）；
   - 不隐藏功能元素（搜索框、分页、主题切换、后台入口）。
4. **常用挂点**（这些类名相对稳定，可以放心美化）：

| 区域 | 选择器 |
| --- | --- |
| 卡片/面板 | `.card` `.panel` `.widget` `.dock-panel` |
| 页头 | `.site-tools` `.topbar` `.brand` |
| 左侧导航 | `.dock` `.dock-nav-a` `.dock-cat` `.dock-brand` |
| 页脚 | `.foot` `.foot-main` `.foot-block` `.foot-items` `.foot-item` `.foot-beian` |
| 反馈 | `.fb-tab` `.fb-card` `.fb-form` `.fbk` |
| 文章正文 | `.content` `.post` `.mdtable` `.tags` `.chip` |

---

## 7. 资源引用

`assets/` 下的文件通过固定前缀访问：

```css
html[data-skin="aurora-glass"] .card {
  background-image: url("/themes/aurora-glass/assets/noise.png");
}
```

- 主题 id 变了，前缀也要跟着改。
- 只支持 `png/jpg/jpeg/webp/svg/woff/woff2/css`；字体用 `@font-face` 引入即可。
- 资源与 `theme.css` 都带 10 分钟缓存，替换后刷新即可。

---

## 8. 安装、启用、停用、删除

1. 后台 → 站点 → **主题包**。
2. 点「下载示例主题包」，解开照着改（里面有 `theme.json` 与带注释的 `theme.css`）。
3. 打包成 zip（`theme.json` 必须在压缩包根目录，不要多包一层文件夹）。
4. 「选择文件」→「上传并安装」。上传后默认**不启用**。
5. 卡片上核对：名称、作者、基础主题、背景、联系方式、反馈入口、体积。
6. 点「启用」：同时把默认主题切到 `base`、按 `background` 切换背景。
7. 「停用」回到内置主题（站点设置里的主题与背景继续生效）。
8. 「下载」可把已安装的包原样取回，方便备份或改版；「删除」只能删未启用的包。

停用或换主题不需要重启服务，前台刷新即生效。

---

## 9. 校验与错误提示

上传时按顺序检查，任一失败都不会落盘：

| 检查 | 失败提示 |
| --- | --- |
| zip 有效性、体积 | 不是有效的 zip / 压缩包超过 3 MB |
| 路径安全 | 包内含非法路径 |
| 文件白名单 | 包内不允许的文件 |
| `theme.json` 存在 | 缺少 theme.json |
| JSON 语法 | theme.json 不是合法 JSON |
| `id` 规则 | id 不合法 |
| `schema` 版本 | schema 高于当前支持 |
| 同名已存在 | 已存在同 id 的主题包，如需替换请勾选「覆盖安装」 |

安装是「先解到临时目录 → 原子改名」，中途失败不会留下半套文件。

---

## 10. 示例包

后台「下载示例主题包」得到的包等价于下面内容（`id` 换成你自己的）：

```json
{
  "schema": 1,
  "id": "aurora-glass",
  "name": "极光玻璃",
  "name_en": "Aurora Glass",
  "version": "1.0.0",
  "base": "dark",
  "background": "scifi",
  "contact": "cards",
  "feedback": "dock",
  "tokens": {
    "--accent": "#5eead4",
    "--accent2": "#7c9cff",
    "--panel": "rgba(18,26,40,.72)",
    "--line": "rgba(94,234,212,.22)",
    "--glow1": "rgba(94,234,212,.26)",
    "--glow2": "rgba(124,156,255,.22)"
  }
}
```

```css
/* theme.css：在 style.css / themes.css / backgrounds.css / skins.css / kb.css 之后加载 */
.card, .panel, .widget {
  backdrop-filter: blur(10px) saturate(120%);
}
.card:hover {
  border-color: var(--accent);
  box-shadow: 0 10px 30px rgba(0, 0, 0, .35);
}
```

---

## 11. 常见问题

- **改了没反应**：先看 `base` 是否与当前前台主题一致（变量只在该主题下覆盖）；再看变量是否在白名单内、值是否被安全规则丢弃。
- **浅色主题下很难看**：说明写死了深色，改成 `var(--xxx)` 取值。
- **换主题后背景变了**：`background` 字段会在启用时切换背景，属于预期行为；留空则不干预。
- **手机上排版乱了**：检查是否给固定宽度或 `position:fixed` 的大块元素，移动端断点 `980px`/`640px`。
- **想改结构**（加一列、改导航顺序）：主题包不支持，需要改源码模板；主题包只负责外观。

---

## 12. 发布前清单

- [ ] `theme.json` 的 `id`、`name`、`name_en`、`description` 都填了
- [ ] `base`、`background`、`contact`、`feedback` 与实际效果一致
- [ ] `tokens` 只用白名单变量，没有写死 `#xxxxxx` 到 `theme.css` 里
- [ ] 在 `dark`、`light`、`sepia` 三种前台主题下都看过一遍
- [ ] 1280 与 390 两个宽度下页脚、反馈入口不重叠
- [ ] `preview.png` 是 16:9，≤ 400 KB
- [ ] zip 根目录只有 `theme.json`、`theme.css`、`preview.png`、`assets/`
