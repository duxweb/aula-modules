---
name: aula-ui
description: Design and build Aula / Lumi Admin pages (JSON specs and JS pages) following the unified Lumi layout, FilterBar, overlay, typography, and component rules. Use whenever creating, redesigning, or reviewing any admin list, search, form, modal, or drawer page.
---

# Aula / Lumi Admin UI Design Rules

Follow these rules strictly whenever creating, editing, or reviewing any Aula / Lumi Admin page (JSON Spec or JS module page).

## 1. List & Search Pages — Strictly Two Layouts Only

Every list, log, or search/retrieval page MUST use `LumiListPage` (`admin.LumiListPage` in JS or `ListPage` in JSON) in **one of two layouts only**. Never hand-roll custom top filter boxes or custom CSS Grid split layouts.

### Mode A: Top `FilterBar` + Results (Default)
- Use `LumiListPage` with `filters` (two-tier `LumiFilterBar`) or `panel` (`inline` / `panel`).
- **Two-tier `FilterBar` rules:**
  - Mark everyday filters (search box, primary category/status/base selects) with `primary: true` so they stay on the single 32px toolbar row.
  - Secondary filters automatically fold behind the native `Filters` toggle button with an active count badge.
  - Inside the advanced panel, **≤ 6-option enums MUST use `widget: 'chips'`** (horizontal 28px option buttons), NOT `widget: 'select'`. Reserve `select` for high-cardinality or searchable lists in the primary toolbar.
- **Results surface:**
  - Tabular records → `grid` (`LumiDataGrid`).
  - Independent cards / search hits → `results` slot inside `LumiListPage`'s surface card:
    - **Card list:** responsive grid (`minmax(240px, 1fr)`).
    - **Search / retrieval list:** standalone card list (strip outer `.lumi-list-page__surface` border/bg so there are no nested double boxes): each hit is a two-band card (tinted header band with source badges + score + context action, and spacious body band with 4-line clamped selectable text + flush-left expand/collapse toggle).

### Mode B: Left Sidebar Filter + Right List
- Use ONLY when filtering requires a persistent category tree (`TreeFilter`) or a persistent multi-parameter workbench form viewed alongside live results.
- Always use `LumiListPage`'s native `aside` slot (fixed-width left panel that stacks automatically on narrow screens) paired with `grid` or `results`.
- Never build a custom two-column CSS Grid page shell, and never stack glowing `variant="card"` switches inside a filter sidebar.

## 2. Create, Edit & Overlays

| Form size | Container |
| :--- | :--- |
| Up to ~5 short fields | Modal (`mode: "modal"` / `LumiDialog`) |
| Larger forms or any textarea | Drawer (`mode: "drawer"` / `LumiDrawer` with a stable `id`) |
| Long content (articles, products) | Dedicated page route (`Resource.Route`) |

- Form controls inside modals, drawers, and `FormPage`/`SettingsForm` ALWAYS use default `md` size and `100%` width — never `size="sm"`.
- `LumiSegmented` inside modals/drawers must set `fullWidth`.
- Hierarchical choices (menus, departments, categories, folders) MUST use `ui.LumiCascader` with tree `{ value, label, children }` options — never flatten paths with `" / "` in `LumiSelect`.
- Prefer `ui.LumiRepeater` over raw JSON textareas or hand-rolled `.map(...)` lists: use `layout="table"` (default) for inline tabular rows, and `layout="card"` (wrapped in `ui.LumiFormField`, with `span: 2` on full-width inputs/textareas) for repeatable form-card blocks.
- Place `LumiIconPicker` and `LumiColorSwatches` on two separate full-width rows — never side-by-side in a 2-column grid (which wraps the `+` custom swatch onto a stray second line).
- Confirm destructive deletes with `ui.LumiPopconfirm`.

## 3. Visual, Component & Typography Guardrails

- **Monochrome shell:** Color marks status only. Use borderless rounded tinted containers (`rounded-panel bg-subtle`) for secondary cards/lists inside modals, drawers, and result surfaces; avoid double-bordered nested cards. One solid primary button per view.
- **Never bold non-body UI chrome:** Navigation items, tabs, segmented controls, breadcrumbs, buttons, badges, table headers, field labels, filter chips, dropdown options, and toasts stay `font-normal` (400). Reserve heavier weights for headings, titles, and KPI metrics.
- **Never use `.text-body`:** It compiles to `color: var(--background)` (invisible in dark mode). Always use `text-sm` for body text and `text-caption` for muted metadata.
- **Never use middle-dot (`·` / `•`) separators:** Separate metadata with `gap-*` spacing, badges, or icon + text pairs.
- **Never put counts in tabs:** Keep `LumiTabs`, `LumiPresetTabs`, `LumiListPage.views`, and `LumiSegmented` labels plain text only.
- **Equal-length concise tab labels:** In Chinese UI, keep labels within any `LumiSegmented`, `LumiTabs`, `LumiPresetTabs`, or `LumiListPage.views` group concise and uniform in character count (e.g., use `全部` instead of `全部类型`, and `全部 / 业务 / 单页 / 表单` instead of `全部类型 / 业务模型 / 单页配置 / 表单`).
- **Valid `LumiButton` sizes only:** `'sm' | 'md' | 'lg'` (never `'xs'`).
- **Empty states:** Always use `admin.LumiEmptyState` (standalone page/surface) or `ui.LumiEmpty` (inside cards/drawers/popovers) — never bare `<p>`/`<div>` text.
- **Public Tailwind safelist only:** In JS/JSON pages, only integer utilities compiled in `public-utilities.css` exist (`{0,1,2,3,4,5,6,8,10,12}` spacing, `border`, `border-{t,b,l,r}`, `rounded-*`, `bg-subtle`, `bg-card`, `gap-*`). Never use fractional utilities (`px-3.5`, `py-2.5`, `gap-1.5`), `divide-*`, opacity modifiers like `border-border/60`, or arbitrary brackets (`max-h-[60vh]`) — use scoped CSS with `--lumi-*` variables instead.
- **i18n parity:** Every user-facing string must use `t('key', 'fallback')` or `{ "$t": "key" }`, keeping `zh-CN.json` and `en-US.json` in 100% key parity.

## 4. Verification Gate

Before finishing any module page change:
1. Run `node --check <changed-js-files>` on every modified JS page.
2. Run the module's Go test suite (`go test -race -count=1 ./...`) and ensure `TestModulePages` (`aulatest.CheckModule`) passes with zero warnings or errors.
