---
name: warm-editorial-ui
description: Restyle or polish Sealo's web UI (web/src, React + Tailwind 3 + shadcn-style HSL CSS variables) in a warm editorial design language — cream canvas, warm-ink text, muted coral primary, serif display headings, dark warm-charcoal surfaces, color-block depth instead of shadows. Use when the user asks to optimize, beautify, restyle, redesign or "make consistent" any page, panel, modal or component, or mentions 暖色/奶油色/珊瑚色/编辑风/优化UI/美化界面. Also use when adding new UI so it matches the system.
---

# Warm Editorial UI（Sealo 版）

把一份暖色编辑风设计系统（完整原始规范见 `references/design-spec.md`）落到 Sealo 这个**业务应用**上。原规范来自营销站，这里已经按应用场景（三栏收件箱、CRM、设置面板、弹窗、暗色模式、中文排版）做了取舍。

> 只借用视觉语言（色彩、字体气质、间距、圆角、层次规则）。**不要**复制任何第三方品牌资产：不用别家的 logo / 放射星标 / 字标 / 文案。品牌标识继续使用 `src/components/SealoMark.tsx`。

## 工作流程

1. **先读现状**：`web/src/index.css`、`web/tailwind.config.js`、目标组件及 `src/components/ui/*`。确认要改的是 token 层还是组件层。
2. **优先改 token，后改组件**。首次应用时先把「Token 映射」一节写入 `index.css`（`:root` 与 `.dark`），再补 `tailwind.config.js` 扩展。这一步就能让 80% 的界面变色。
3. **再逐个组件处理**：一次只改一个组件/面板，清理硬编码颜色（`#2563EB`、`blue-*`、`slate-*`、`gray-*`、`bg-white` 等）→ 换成语义类（`bg-background`、`bg-card`、`text-muted-foreground`、`border-border`、`bg-primary`）。用 `grep -rnE "#[0-9A-Fa-f]{6}|(blue|slate|gray|zinc|indigo|sky)-[0-9]{2,3}|bg-white" web/src` 找残留。
4. **检查清单**（见末尾）逐条过一遍；能跑的话 `cd web && pnpm build` 确认无类型/构建错误，并用 Playwright 截图亮/暗两种模式自查。
5. 不改业务逻辑、不改文案含义、不改组件 props；只动样式和必要的结构包裹。

## 已落地状态（2026-12 首次全量应用后）

Token 层、`tailwind.config.js`、`index.css` 组件类（`.ui-card` / `.ui-float` / `.ui-input` / `.ui-btn-*` / `.ui-display` / `.ui-title`）已经是 Warm Editorial。**以 `web/src/index.css` 与 `web/tailwind.config.js` 中的实际值为准**，下文 Token 映射仅作参考。后续优化重点是组件层细节。

应用场景下与原规范的几处取舍（保持一致）：
- 多了一个 `--frame` token（`bg-frame`）：应用外框/侧栏底色（亮 `#f5f0e8`，暗比 background 更深）。主内容面板用 `bg-background`（canvas），原先的「白色面板」一律对应 `bg-background`，而不是 `bg-card`。
- `bg-card`（#efe9de）留给真正的内容卡块：StatCard、登录卡、引导页右栏、己方聊天气泡、AI 回复块。
- 颜色 token 都以 `hsl(var(--x) / <alpha-value>)` 定义，所以 `bg-primary/10`、`border-border/80` 这类透明度写法可用。
- `.font-serif` 已全局设 `lining-nums`（Cormorant 默认旧式数字会把 0/1 显示成 O/I）。衬线数字若带 `tabular-nums`，需同时写 `lining-nums`。
- **数据配色不是 UI 外观**：用户可选的分类色（`src/lib/dictionary.ts` 的 `DICT_COLOR_OPTIONS`）、状态色（emerald/amber/rose）保留原色相，不要并成珊瑚色，否则分类无法区分。
- 头像用扁平暖色板（见 `Primitives.tsx` 的 `AVATAR_PALETTES`），不用渐变。
- violet/purple 已统一成 teal（设计里的第二强调色）。
- 深色"产品面"已用于：引导页产品预览、Copilot 代码块、Toast、Copilot 打开态按钮（暗色模式下改用 `dark:bg-accent`，否则与外框融为一体）。

## 核心原则

- **奶油色画布，不用纯白、不用冷灰**。页面底 `canvas #faf9f5`，卡片/分区用更深一级的奶油色，而非白卡 + 阴影。
- **珊瑚色稀缺**：`primary #cc785c` 只给主按钮、当前选中态的关键标记、焦点环、链接。不要拿来涂大面积装饰、图标、标签。
- **深色暖炭表面**（`#181715`）用于"产品感"区域：代码/日志/JSON、终端、AI Copilot 输出块、Boss 看板的重点 KPI 卡、精选/推荐卡。
- **层次靠色块，不靠阴影**：canvas → surface-soft → surface-card → surface-cream-strong 逐级加深；边框用 1px `hairline`。阴影只允许 `0 1px 3px rgba(20,20,19,0.08)`，用于浮层（下拉、popover、toast、modal）。
- **衬线标题 + 人文无衬线正文**：页面级/面板级标题用衬线 400 字重 + 负字距；正文、按钮、表格、导航用无衬线。衬线标题**永不加粗**；要强调就加大字号。
- **不引入第四种表面色调**：只有奶油、珊瑚、暖炭。不要紫色卡片、绿色分区、蓝色高亮底。语义色（success/warning/error）只用于状态点、小徽标、校验信息。
- **相邻区块不要用同一种表面**：奶油 → 奶油卡 → 深色 → 奶油……交替出节奏（主要针对看板、设置、登录/引导页这类长页面）。
- **交互态克制**：主按钮按下/hover 变 `primary-active`；列表项 hover 用 `surface-soft`；除此之外不加花哨 hover 动效。过渡统一 `transition-colors duration-150`。

## Token 映射（写入 `web/src/index.css`）

项目用 `hsl(var(--x))`，所以值写成 `H S% L%`：

```css
:root {
  /* Warm Editorial — light */
  --background: 48 33% 97.1%;        /* canvas #faf9f5 */
  --foreground: 60 3% 7.6%;          /* ink #141413 */
  --card: 39 35% 90.4%;              /* surface-card #efe9de（内容卡） */
  --card-foreground: 60 3% 7.6%;
  --popover: 48 33% 97.1%;           /* 浮层用 canvas + hairline + 轻阴影 */
  --popover-foreground: 60 3% 7.6%;
  --primary: 15 52% 58%;             /* coral #cc785c */
  --primary-active: 15 46% 45.3%;    /* #a9583e */
  --primary-foreground: 0 0% 100%;
  --secondary: 37 39% 93.5%;         /* surface-soft #f5f0e8 */
  --secondary-foreground: 60 3% 7.6%;
  --muted: 37 39% 93.5%;
  --muted-foreground: 45 4% 40.8%;   /* muted #6c6a64 */
  --muted-soft: 45 5% 53.3%;         /* #8e8b82 caption / 版权 */
  --body: 60 3% 23.3%;               /* #3d3d3a 正文段落 */
  --accent: 38 32% 86.7%;            /* surface-cream-strong #e8e0d2（选中 tab/行） */
  --accent-foreground: 60 3% 7.6%;
  --border: 30 22% 87.5%;            /* hairline #e6dfd8 */
  --border-soft: 35 23% 89.8%;       /* hairline-soft #ebe6df */
  --input: 30 22% 87.5%;
  --ring: 15 52% 58%;
  --surface-dark: 40 7% 8.8%;        /* #181715 */
  --surface-dark-elevated: 36 7% 13.5%; /* #252320 */
  --surface-dark-soft: 45 7% 11.4%;  /* #1f1e1b */
  --on-dark: 48 33% 97.1%;
  --on-dark-soft: 42 5% 60.8%;       /* #a09d96 */
  --success: 135 39% 54%;            /* #5db872 */
  --warning: 45 78% 46%;             /* #d4a017 */
  --destructive: 0 53% 52.4%;        /* #c64545 */
  --destructive-foreground: 0 0% 100%;
  --accent-teal: 168 39% 54%;        /* #5db8a6 在线/连接状态点 */
  --accent-amber: 32 76% 63%;        /* #e8a55a 分类徽标 */
  --radius: 0.75rem;                 /* lg 12px；md=10px→建议直接用 8px，见圆角 */
}

.dark {
  /* 暗色模式：整体落到暖炭色系，不要回到冷蓝黑 */
  --background: 40 7% 8.8%;          /* #181715 */
  --foreground: 48 33% 97.1%;        /* on-dark */
  --card: 45 7% 11.4%;               /* #1f1e1b */
  --card-foreground: 48 33% 97.1%;
  --popover: 36 7% 13.5%;            /* #252320 */
  --popover-foreground: 48 33% 97.1%;
  --primary: 15 63% 59.6%;           /* 暗底上略提亮的珊瑚 #d97757 */
  --primary-active: 15 52% 52%;
  --primary-foreground: 0 0% 100%;
  --secondary: 36 7% 13.5%;
  --secondary-foreground: 48 33% 97.1%;
  --muted: 36 7% 13.5%;
  --muted-foreground: 42 5% 60.8%;   /* on-dark-soft */
  --muted-soft: 42 4% 48%;
  --body: 45 10% 82%;
  --accent: 38 8% 18.8%;             /* #34312c 选中态 */
  --accent-foreground: 48 33% 97.1%;
  --border: 38 8% 18.8%;             /* #34312c */
  --border-soft: 38 7% 15.5%;
  --input: 38 7% 21.2%;              /* #3a3732 */
  --ring: 15 63% 59.6%;
  --surface-dark: 45 7% 6%;          /* 暗色下"深色块"再压一级 */
  --surface-dark-elevated: 36 7% 13.5%;
  --surface-dark-soft: 40 7% 8.8%;
  --on-dark: 48 33% 97.1%;
  --on-dark-soft: 42 5% 60.8%;
}
```

同时把 `index.html` 里 `selection:bg-[#2563EB]/15 …` 换成 `selection:bg-primary/20 selection:text-foreground`，favicon 的 `fill='%232563EB'` 换成 `%23cc785c`。

### tailwind.config.js 扩展

```js
colors: {
  // 保留已有 border/input/ring/background/foreground/primary/... 并补充：
  primary: { DEFAULT: 'hsl(var(--primary))', active: 'hsl(var(--primary-active))', foreground: 'hsl(var(--primary-foreground))' },
  popover: { DEFAULT: 'hsl(var(--popover))', foreground: 'hsl(var(--popover-foreground))' },
  destructive: { DEFAULT: 'hsl(var(--destructive))', foreground: 'hsl(var(--destructive-foreground))' },
  body: 'hsl(var(--body))',
  'muted-soft': 'hsl(var(--muted-soft))',
  'border-soft': 'hsl(var(--border-soft))',
  success: 'hsl(var(--success))',
  warning: 'hsl(var(--warning))',
  teal: 'hsl(var(--accent-teal))',
  amber: 'hsl(var(--accent-amber))',
  dark: {
    DEFAULT: 'hsl(var(--surface-dark))',
    elevated: 'hsl(var(--surface-dark-elevated))',
    soft: 'hsl(var(--surface-dark-soft))',
    fg: 'hsl(var(--on-dark))',
    'fg-soft': 'hsl(var(--on-dark-soft))',
  },
},
fontFamily: {
  serif: ['"Tiempos Headline"', '"Cormorant Garamond"', '"EB Garamond"', '"Noto Serif SC"', '"Source Han Serif SC"', '"Songti SC"', 'Georgia', 'serif'],
  sans: ['Inter', '-apple-system', 'BlinkMacSystemFont', '"HarmonyOS Sans SC"', '"PingFang SC"', '"Microsoft YaHei UI"', '"Microsoft YaHei"', 'sans-serif'],
  mono: ['"JetBrains Mono"', 'ui-monospace', 'SFMono-Regular', 'Menlo', 'monospace'],
},
borderRadius: { xs: '4px', sm: '6px', md: '8px', lg: '12px', xl: '16px' },
boxShadow: { soft: '0 1px 3px rgba(20,20,19,0.08)' },
```

注意：改 `borderRadius` 会覆盖原来基于 `--radius` 的 `lg/md/sm`，属预期行为（md=8 给按钮/输入，lg=12 给卡片）。

### 字体加载

在 `index.html` `<head>` 加（网络不可达时回退链仍然可用）：

```html
<link rel="preconnect" href="https://fonts.googleapis.com" />
<link href="https://fonts.googleapis.com/css2?family=Cormorant+Garamond:wght@500;600&family=Inter:wght@400;500;600&family=JetBrains+Mono:wght@400;500&display=swap" rel="stylesheet" />
```

Cormorant Garamond 作为衬线替代时用 **500** 字重 + `-0.02em` 字距（它的 400 太细）。中文标题会回退到宋体系（Noto Serif SC / 思源宋体 / Songti SC），这是想要的效果；如果某个标题以中文为主且在 Windows 上显示发虚，可以对它退回 `font-sans font-medium`。

## 字号层级（应用场景版）

营销站的 64/48px 大标题在应用里只用于登录页、SetupWizard 首屏、空状态插画页。工作区内部收紧：

| 用途 | Tailwind | 说明 |
|---|---|---|
| 登录/引导主标题 | `font-serif text-5xl leading-[1.1] tracking-[-0.02em] font-normal` | display-lg 48px |
| 页面/面板标题（如"客户 CRM""系统设置"） | `font-serif text-[28px] leading-[1.2] tracking-[-0.01em] font-normal` | display-sm |
| 区块标题 / 弹窗标题 | `font-serif text-[22px] leading-tight tracking-[-0.01em]` 或 `text-lg font-medium` | 弹窗内容多时用无衬线 |
| 卡片标题 / 列表主行 | `text-base font-medium` (16/500) | title-sm |
| 正文 | `text-sm leading-[1.55] text-body` 或 `text-[15px]` | 应用内正文 14px 为主 |
| 次要说明 | `text-[13px] text-muted-foreground` | caption |
| 分类标签 / 表头 | `text-xs font-medium uppercase tracking-[0.12em] text-muted-foreground` | caption-uppercase；中文表头不要 uppercase/大字距 |
| 大数字 KPI | `font-serif text-4xl tracking-[-0.02em]` | 数字用衬线很好看 |
| 代码/ID/日志 | `font-mono text-[13px] leading-[1.6]` | |

## 组件配方

**按钮**
- 主：`h-10 px-5 rounded-md bg-primary text-primary-foreground text-sm font-medium hover:bg-primary-active active:bg-primary-active disabled:bg-border disabled:text-muted-foreground transition-colors`
- 次：`h-10 px-5 rounded-md bg-background text-foreground border border-border text-sm font-medium hover:bg-secondary`
- 深色块上的次按钮：`bg-dark-elevated text-dark-fg`（深色上不反白）
- 珊瑚色块上的按钮：`bg-background text-foreground`
- 文字按钮：`text-foreground hover:underline underline-offset-4`；正文内链接：`text-primary hover:underline`
- 图标按钮：`size-9 rounded-full border border-border bg-background text-foreground hover:bg-secondary`；工具栏小图标按钮可用 `size-8 rounded-md hover:bg-secondary`
- 小尺寸（表格行内）：`h-8 px-3 rounded-sm text-[13px]`

**输入框**：`h-10 px-3.5 rounded-md bg-background border border-input text-sm placeholder:text-muted-soft focus:outline-none focus:border-primary focus:ring-[3px] focus:ring-primary/15`；错误态 `border-destructive focus:ring-destructive/15`，下方 `text-[13px] text-destructive`。

**卡片**
- 内容卡：`rounded-lg bg-card p-6`（应用内 24px；大面板/看板可用 p-8），无边框无阴影
- 描边卡（放在 `bg-card` 区域里时）：`rounded-lg bg-background border border-border p-6`
- 深色产品卡：`rounded-lg bg-dark text-dark-fg p-6`，内嵌代码块 `rounded-md bg-dark-soft p-4 font-mono text-[13px]`，次要文字 `text-dark-fg-soft`
- 珊瑚强调卡（极少用，如升级提示/关键引导）：`rounded-lg bg-primary text-primary-foreground p-8`，标题用衬线

**导航 / 侧栏（WorkspaceLayout）**
- 顶栏 `h-16 bg-background border-b border-border`；侧栏 `bg-secondary` 或 `bg-background border-r border-border`
- 导航项：`h-9 px-3.5 rounded-md text-sm font-medium text-muted-foreground hover:bg-secondary hover:text-foreground`；当前项 `bg-accent text-foreground`（不要用珊瑚底；可在左侧加 2px 珊瑚竖条做标记）

**Tabs / 筛选**：未选 `px-3.5 py-2 rounded-md text-sm font-medium text-muted-foreground`；选中 `bg-card text-foreground`（在 `bg-card` 容器内则用 `bg-accent`）。

**徽标**
- 普通：`inline-flex items-center rounded-full bg-card px-3 py-1 text-[13px] font-medium text-foreground`
- 强调（NEW/BETA）：`rounded-full bg-primary text-primary-foreground px-3 py-1 text-xs font-medium uppercase tracking-[0.12em]`
- 状态：用 `size-2 rounded-full bg-success|bg-warning|bg-destructive|bg-teal` 圆点 + 中性文字，而不是整块彩色底

**列表 / 收件箱三栏（InboxThreeColumn）**
- 栏与栏之间用 `border-border` 分隔，栏底色在 `background` 与 `secondary` 间交替
- 会话行 `px-4 py-3 hover:bg-secondary`；选中 `bg-accent`；未读用 `font-medium text-foreground` + 珊瑚小圆点
- 聊天气泡：对方 `bg-card text-foreground rounded-lg`，己方 `bg-dark text-dark-fg rounded-lg`（不用珊瑚气泡）；时间戳 `text-xs text-muted-soft`

**表格**：表头 `bg-secondary text-xs font-medium text-muted-foreground`，行分隔 `border-b border-border-soft`，行 hover `bg-secondary/60`，数字列 `tabular-nums text-right`。

**浮层（Modal / Drawer / Popover / Toast）**：`bg-popover border border-border rounded-xl shadow-soft`；遮罩 `bg-[#141413]/40`；Modal 内边距 `p-6`～`p-8`，标题衬线。Toast/全局提示可用深色 `bg-dark text-dark-fg rounded-lg p-4`。

**空状态**：居中，`font-serif text-[28px]` 标题 + `text-muted-foreground` 说明 + 一个主按钮；可配极简线稿（珊瑚 + 墨色描边）。

**Copilot / AI 输出（CopilotDrawer、CopilotMarkdown）**：抽屉底色 `background`；AI 回复正文 `text-body leading-[1.6]`；代码块走深色产品卡样式；引用块 `border-l-2 border-primary pl-4 text-muted-foreground`。

## 间距与布局

- 4px 基数：4 / 8 / 12 / 16 / 24 / 32 / 48 / 96（Tailwind 1 / 2 / 3 / 4 / 6 / 8 / 12 / 24）
- 工作区面板内：区块间 `gap-8`～`gap-12`，卡片内 `p-6`；登录/引导/营销式长页面区块间用 `py-24`
- 内容最大宽度 ~1200px（`max-w-[1200px] mx-auto`）；设置类表单最大宽 `max-w-2xl`
- 网格：卡片 3 列 → 平板 2 列 → 手机 1 列（减列，不缩卡片）；代码块在小屏横向滚动不换行
- 响应式断点：`md` 768 时侧栏收为汉堡/抽屉

## 不要做

- 不要纯白底、冷灰（slate/gray/zinc）、蓝色主色或青色强调残留
- 不要给衬线标题加粗；不要用 Inter 做页面级大标题
- 不要到处涂珊瑚色（图标、普通标签、装饰条、大背景）
- 不要用大阴影 / 渐变 / 毛玻璃制造层次
- 不要引入新色相的表面（紫、绿、蓝底卡片）
- 不要复制第三方品牌 logo、星标、字标或文案

## 可访问性提醒

白字在 `#cc785c` 上对比度约 3.1:1，只满足大字号/粗体（≥18.66px bold 或 ≥24px）的 AA。主按钮 14px/500 文字属于边界情况：保持现状可接受（与原规范一致），若需要严格 AA，把主按钮底色改用 `primary-active (#a9583e, ~4.9:1)`，或将按钮文字提到 15px+600。正文链接用珊瑚色时同理，必要时换 `text-primary-active`。焦点环必须可见（`ring-primary/15` 太淡时加 `border-primary`）。

## 完成前检查清单

- [ ] 亮色：画布是奶油色，没有残留纯白大面积和冷灰/蓝色
- [ ] 暗色：整体为暖炭色，没有冷蓝黑；文字可读
- [ ] 珊瑚只出现在主按钮、焦点、链接、选中标记、极少数强调卡
- [ ] 页面级标题为衬线 400 + 负字距；正文/控件为无衬线
- [ ] 圆角：按钮/输入 8px，卡片 12px，浮层/大容器 16px，徽标 pill
- [ ] 卡片靠色块区分，阴影仅出现在浮层
- [ ] `grep` 硬编码颜色无新增残留
- [ ] `pnpm build` 通过；亮/暗模式截图自查
- [ ] 分类/状态等数据配色仍可区分

## 本地预览与截图

1. `pnpm --dir web build` 后 `CGO_ENABLED=0 go build -o bin/sealo ./cmd/sealo`（dist 会被 embed，需先 build web；`web/dist/.keep` 要保留）。
2. 在临时目录用 `SEALO_HTTP_ADDR=127.0.0.1:8080 SEALO_DATA_DIR=./data SEALO_DB_DSN=./data/sealo.db SEALO_WA_STORE_DSN=./data/wa_store.db SEALO_NO_BROWSER=1` 启动后端。
3. `pnpm --dir web dev --host 127.0.0.1`（5173，已代理 `/api`）。
4. 首次需 `POST /api/v1/bootstrap/init` 建管理员；登录后把 token 写入 `localStorage.sealo_auth_token`，主题写 `localStorage.sealo_theme = light|dark`，用侧栏 `nav button` 的文字切换面板逐一截图。
