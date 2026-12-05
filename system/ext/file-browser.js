// The file library, shared by the Files page (`mode: 'page'`) and by the
// attachment picker (`mode: 'picker'`). Every byte goes through the signed API
// client: thumbnails, previews and downloads are fetched as blobs and their
// object URLs stay local to this tab; a copied link names the admin page, never
// a token or a blob. Built from Lumi components; the layout rules use Lumi's
// theme tokens.
import { fileFolderDialog } from './file-folder-dialog.js'
import { folderActionKeys, renameFolderBranches, removeFolderBranches } from './file-folder-tools.js'
import { fileTools, previewDialog } from './file-tools.js'

const STYLE = `
.aula-fb{position:relative;container-type:inline-size;display:flex;flex-direction:column;min-width:0;min-height:0;flex:1;background:var(--card)}
.aula-fb__bar{display:flex;align-items:center;gap:var(--lumi-space-2);flex-wrap:wrap;padding:var(--lumi-space-3) var(--lumi-space-4);border-bottom:1px solid var(--border)}
.aula-fb--picker .aula-fb__bar{padding:var(--lumi-space-2) var(--lumi-space-3);flex-wrap:nowrap;border-bottom-color:color-mix(in oklab,var(--border) 60%,transparent)}
.aula-fb--picker .aula-fb__search{flex:0 1 16rem;max-width:16rem;min-width:0}
.aula-fb--picker .aula-fb__kind{flex:0 1 8rem}
.aula-fb--picker .aula-fb__close{flex:none;margin-inline-start:auto}
.aula-fb__search{flex:1 1 12.5rem;min-width:0}
.aula-fb__kind{flex:0 0 9.375rem;min-width:0}
.aula-fb__spacer{flex:1}
.aula-fb__file{display:none}
.aula-fb__sub{display:flex;align-items:center;gap:var(--lumi-space-3);min-height:2.5rem;padding:var(--lumi-space-1) var(--lumi-space-4);border-bottom:1px solid var(--border)}
.aula-fb__count{color:var(--muted-foreground);font-size:var(--lumi-fs-caption);white-space:nowrap}
.aula-fb__alert{padding:var(--lumi-space-3) var(--lumi-space-4) 0}
.aula-fb__main{display:flex;flex:1;min-height:0}
.aula-fb__body{position:relative;flex:1;min-width:0;min-height:15rem;overflow:auto;outline:none}
.aula-fb__body[aria-busy=true]>.aula-fb__items{opacity:.6;transition:opacity .15s}
.aula-fb__state{display:flex;align-items:center;justify-content:center;min-height:15rem;padding:var(--lumi-space-4)}
.aula-fb__items{margin:0;padding:var(--lumi-space-3);list-style:none}
.aula-fb__items--grid{display:grid;grid-template-columns:repeat(auto-fill,minmax(9.25rem,1fr));gap:var(--lumi-space-3)}
.aula-fb--picker .aula-fb__items--grid{grid-template-columns:repeat(auto-fill,minmax(7.5rem,1fr));gap:var(--lumi-space-2)}
.aula-fb__items--list{padding:var(--lumi-space-1) var(--lumi-space-2)}
.aula-fb__item{position:relative;min-width:0;border-radius:var(--lumi-radius-control)}
.aula-fb__main-btn{all:unset;box-sizing:border-box;display:flex;width:100%;min-width:0;cursor:pointer;border-radius:inherit;color:var(--foreground);-webkit-tap-highlight-color:transparent}
.aula-fb__main-btn:focus-visible{outline:none}
.aula-fb__item:has(>.aula-fb__main-btn:focus-visible){outline:2px solid var(--ring);outline-offset:-2px}
.aula-fb[data-fb-quiet] .aula-fb__item:has(>.aula-fb__main-btn:focus-visible){outline:none}
@supports not selector(:has(*)){.aula-fb__main-btn:focus-visible{outline:2px solid var(--ring);outline-offset:-2px}}
.aula-fb__item[data-disabled] .aula-fb__main-btn{cursor:not-allowed}
.aula-fb__items--grid .aula-fb__item{border:1px solid transparent;background:transparent;transition:border-color .15s,box-shadow .15s}
.aula-fb__items--grid .aula-fb__item:hover{border-color:color-mix(in oklab,var(--foreground) 22%,var(--border))}
.aula-fb__items--grid .aula-fb__main-btn{flex-direction:column}
.aula-fb__items--grid .aula-fb__thumb{width:100%;aspect-ratio:4/3;border-radius:calc(var(--lumi-radius-control) - 1px) calc(var(--lumi-radius-control) - 1px) 0 0}
.aula-fb__items--grid .aula-fb__text{padding:var(--lumi-space-2);padding-inline-end:2.25rem}
.aula-fb__items--grid .aula-fb__more{position:absolute;inset-inline-end:var(--lumi-space-1);bottom:var(--lumi-space-1)}
.aula-fb__items--list .aula-fb__item+.aula-fb__item{margin-top:1px}
.aula-fb__items--list .aula-fb__item:hover{background:var(--lumi-hover-bg)}
.aula-fb__items--list .aula-fb__main-btn{align-items:center;gap:var(--lumi-space-3);min-height:2.5rem;padding:var(--lumi-space-1) var(--lumi-space-2);padding-inline-end:2.75rem}
.aula-fb__items--list .aula-fb__thumb{flex:0 0 2rem;width:2rem;height:2rem;border-radius:var(--lumi-radius-item)}
.aula-fb__items--list .aula-fb__text{flex:1;min-width:0}
.aula-fb__items--list .aula-fb__more{position:absolute;inset-inline-end:var(--lumi-space-1);top:50%;transform:translateY(-50%)}
.aula-fb__col{flex:0 0 auto;color:var(--muted-foreground);font-size:var(--lumi-fs-caption);white-space:nowrap;text-align:end}
.aula-fb__col--size{width:5.5rem}
.aula-fb__col--date{width:9.5rem}
.aula-fb__items .aula-fb__item[data-selected]{background:var(--lumi-selected-bg)}
.aula-fb__item[data-disabled] .aula-fb__thumb,.aula-fb__item[data-disabled] .aula-fb__text{opacity:.55}
.aula-fb__thumb{position:relative;display:flex;align-items:center;justify-content:center;overflow:hidden;background:var(--muted);color:var(--muted-foreground)}
.aula-fb__thumb img{display:block;width:100%;height:100%;object-fit:cover}
.aula-fb__thumb svg{width:1.5rem;height:1.5rem}
.aula-fb__thumb[data-state=loading]::after{content:"";position:absolute;inset:0;background:linear-gradient(90deg,transparent,color-mix(in oklab,var(--foreground) 6%,transparent),transparent);animation:aula-fb-shine 1.2s infinite}
@keyframes aula-fb-shine{from{transform:translateX(-100%)}to{transform:translateX(100%)}}
@media (prefers-reduced-motion:reduce){.aula-fb__thumb[data-state=loading]::after{animation:none}}
.aula-fb__check{position:absolute;top:var(--lumi-space-2);inset-inline-start:var(--lumi-space-2);display:flex;align-items:center;justify-content:center;width:1.125rem;height:1.125rem;border:1.5px solid color-mix(in oklab,var(--foreground) 35%,transparent);border-radius:var(--lumi-radius-item);background:var(--card);color:var(--primary-foreground)}
.aula-fb__check svg{width:.75rem;height:.75rem}
.aula-fb__item[data-selected] .aula-fb__check{border-color:var(--primary);background:var(--primary)}
.aula-fb__item[data-disabled] .aula-fb__check{border-color:var(--border);background:var(--muted);color:var(--muted-foreground)}
.aula-fb__items--list .aula-fb__check{position:static;flex:0 0 auto}
.aula-fb__name{display:block;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;font-size:var(--lumi-fs-label);font-weight:var(--lumi-font-weight-medium)}
.aula-fb__meta{display:flex;align-items:center;gap:var(--lumi-space-1);margin-top:2px;overflow:hidden;color:var(--muted-foreground);font-size:var(--lumi-fs-caption);white-space:nowrap}
.aula-fb__meta>span{overflow:hidden;text-overflow:ellipsis}
.aula-fb__tag{flex:0 0 auto;padding:0 var(--lumi-space-1);border-radius:var(--lumi-radius-item);background:var(--muted);color:var(--muted-foreground);font-size:var(--lumi-fs-caption)}
.aula-fb__folder-more{display:flex;flex:none}
.aula-fb__folder-editor{display:flex;flex:1;min-width:0;flex-direction:column;gap:var(--lumi-space-1);white-space:normal}
.aula-fb__item>.aula-fb__folder-editor{padding:var(--lumi-space-2)}
.aula-fb__folder-edit-buttons{display:flex;gap:var(--lumi-space-1);flex-wrap:wrap}
.aula-fb__folder-error{color:var(--lumi-text-danger);font-size:var(--lumi-fs-caption);overflow-wrap:anywhere}
.aula-fb__more{opacity:.75}
.aula-fb__item:hover .aula-fb__more,.aula-fb__item:focus-within .aula-fb__more{opacity:1}
.aula-fb__foot{display:flex;align-items:center;gap:var(--lumi-space-2);flex-wrap:wrap;padding:var(--lumi-space-2) var(--lumi-space-4);border-top:1px solid var(--border)}
.aula-fb--picker .aula-fb__foot{padding:var(--lumi-space-2) var(--lumi-space-3)}
.aula-fb__selected{flex:1;min-width:0;color:var(--muted-foreground);font-size:var(--lumi-fs-label)}
.aula-fb__detail{position:absolute;inset-block:0;inset-inline-end:0;z-index:2;display:flex;flex-direction:column;width:min(22rem,100%);pointer-events:none}
.aula-fb__detail-card{box-sizing:border-box;display:flex;flex-direction:column;gap:var(--lumi-space-4);max-height:100%;min-height:0;padding:var(--lumi-space-4);overflow:auto;overscroll-behavior:contain;border:1px solid color-mix(in oklab,var(--border) 60%,var(--card));border-radius:var(--lumi-radius-panel);background:color-mix(in oklab,var(--muted) 65%,var(--card));color:var(--card-foreground,var(--foreground));pointer-events:auto}
.aula-fb__detail-head{display:grid;grid-template-columns:minmax(0,1fr) auto;gap:var(--lumi-space-1) var(--lumi-space-2);align-items:start}
.aula-fb__detail-head h2{display:-webkit-box;margin:0;padding-top:.3rem;overflow:hidden;-webkit-box-orient:vertical;-webkit-line-clamp:4;font-size:var(--lumi-fs-section);font-weight:var(--lumi-font-weight-semibold);line-height:var(--lumi-leading-tight);overflow-wrap:anywhere}
.aula-fb__detail-meta{grid-column:1/-1;display:flex;flex-wrap:wrap;gap:0 var(--lumi-space-3);margin:0;color:var(--muted-foreground);font-size:var(--lumi-fs-caption);line-height:var(--lumi-leading-body)}
.aula-fb__detail-meta time{color:var(--foreground)}
.aula-fb__detail-meta span+time{margin-inline-start:var(--lumi-space-1)}
.aula-fb__detail-media{all:unset;box-sizing:border-box;position:relative;display:flex;flex:0 0 auto;border-radius:var(--lumi-radius-control);background:color-mix(in oklab,var(--muted) 70%,transparent);color:var(--muted-foreground);overflow:hidden;transition:background-color .15s}
button.aula-fb__detail-media{cursor:zoom-in}
button.aula-fb__detail-media:hover{background:var(--muted)}
.aula-fb__detail-media:focus-visible{outline:2px solid var(--ring);outline-offset:2px}
.aula-fb__detail-media .aula-fb__thumb{box-sizing:border-box;width:100%;min-height:6rem;max-height:min(18rem,40dvh);background:none}
.aula-fb__detail-media .aula-fb__thumb img{width:auto;height:auto;max-width:100%;max-height:min(18rem,40dvh);object-fit:contain}
.aula-fb__detail-media .aula-fb__thumb svg{width:2.5rem;height:2.5rem}
.aula-fb__detail-zoom{position:absolute;top:var(--lumi-space-2);inset-inline-end:var(--lumi-space-2);display:flex;padding:var(--lumi-space-1);border-radius:var(--lumi-radius-item);background:color-mix(in oklab,var(--card) 85%,transparent);color:var(--foreground);opacity:0;transition:opacity .15s}
.aula-fb__detail-zoom svg{width:1rem;height:1rem}
button.aula-fb__detail-media:hover .aula-fb__detail-zoom,button.aula-fb__detail-media:focus-visible .aula-fb__detail-zoom{opacity:1}
.aula-fb__detail-hint{position:absolute;inset-inline:var(--lumi-space-2);bottom:var(--lumi-space-2);display:flex;align-items:center;justify-content:center;gap:var(--lumi-space-1);font-size:var(--lumi-fs-caption);text-align:center}
.aula-fb__detail-hint svg{flex:0 0 auto;width:.875rem;height:.875rem}
button.aula-fb__detail-media:hover .aula-fb__detail-hint{color:var(--foreground)}
.aula-fb__detail-actions{display:flex;align-items:center;gap:var(--lumi-space-2)}
.aula-fb__detail-actions>button{flex:1 1 0;min-width:0}
.aula-fb__detail-more{display:flex;flex:0 0 auto}
.aula-fb__menu{position:absolute;z-index:var(--lumi-z-popover);display:flex;flex-direction:column;gap:2px;min-width:var(--lumi-menu-min-width);max-width:calc(100vw - 1rem);padding:var(--lumi-menu-padding);box-shadow:var(--shadow-overlay);outline:none}
.aula-fb__menu-item{all:unset;box-sizing:border-box;display:flex;align-items:center;gap:var(--lumi-space-2);min-height:2rem;padding:0 var(--lumi-space-2);border-radius:var(--lumi-radius-item);color:var(--popover-foreground,var(--foreground));font-size:var(--lumi-fs-label);cursor:pointer;white-space:nowrap}
.aula-fb__menu-item svg{width:1rem;height:1rem;flex:0 0 auto}
.aula-fb__menu-item:hover,.aula-fb__menu-item:focus-visible{background:var(--lumi-hover-bg)}
.aula-fb__menu-item:focus-visible{outline:2px solid var(--ring);outline-offset:-2px}
.aula-fb__menu-item[data-tone=danger]{color:var(--lumi-text-danger)}
.aula-fb__menu-item:disabled{opacity:.4;cursor:default}
.aula-fb__menu-sep{height:1px;margin:2px 0;background:var(--border)}
.aula-fb__form{display:flex;flex-direction:column;gap:var(--lumi-space-4)}
.aula-fb--page{gap:0;background:none}
.aula-fb--page .aula-fb__main{position:relative;align-items:stretch;margin-block-start:var(--lumi-space-4)}
.aula-fb__header-crumbs{min-width:0;max-width:100%}
.aula-fb__header-crumbs [data-slot="breadcrumb-list"]{gap:var(--lumi-space-1);font-size:var(--lumi-fs-page);line-height:var(--lumi-leading-tight);letter-spacing:-.02em}
.aula-fb__header-crumbs [data-slot="breadcrumb-link"]{max-width:14rem;padding:2px var(--lumi-space-2);margin-inline:-2px;font-weight:var(--lumi-font-weight-medium);color:var(--muted-foreground);border-radius:var(--lumi-radius-item);transition:color .15s,background-color .15s}
.aula-fb__header-crumbs [data-slot="breadcrumb-item"]:first-child [data-slot="breadcrumb-link"]{margin-inline-start:-6px}
.aula-fb__header-crumbs [data-slot="breadcrumb-link"]:hover{color:var(--foreground);background:var(--lumi-hover-bg)}
.aula-fb__header-crumbs [data-slot="breadcrumb-page"]{max-width:min(24rem,100%);font-weight:var(--lumi-font-weight-semibold);color:var(--foreground)}
.aula-fb__header-crumbs [data-slot="breadcrumb-separator"] svg{width:1.125rem;height:1.125rem}
.aula-fb__header-crumbs [data-slot="breadcrumb-overflow"]{width:1.75rem;height:1.75rem}
.aula-fb__page-tools{display:flex;align-items:center;justify-content:space-between;gap:var(--lumi-space-3);flex-wrap:wrap;min-width:0}
.aula-fb__page-tools>.lumi-filter-bar{flex:0 1 auto;min-width:0;max-width:100%}
.aula-fb__page-tools [data-slot="filters"][data-layout="inline"] [data-slot="filters-field"][data-widget="select"]{flex:0 0 auto;min-width:0}
.aula-fb__page-tools [data-slot="filters"][data-layout="inline"] [data-slot="filters-field"][data-widget="search"]{flex:0 1 14rem;width:14rem;min-width:10rem;max-width:14rem}
.aula-fb__page-views{display:flex;align-items:center;gap:var(--lumi-space-2);flex:0 0 auto;margin-inline-start:auto;min-height:var(--lumi-control-md)}
.aula-fb--page .aula-fb__alert{padding:0}
.lumi-admin-page:has(>.aula-files-page){display:flex;flex-direction:column;height:100%;min-height:0}
.lumi-admin-page:has(>.aula-files-page .aula-fb--page>.aula-fb__foot){padding-block-end:var(--lumi-space-1)}
.aula-files-page{--aula-fb-control:var(--lumi-control-md);--aula-fb-font:var(--lumi-fs-control);flex:1;min-height:0}
.lumi-admin-page>.aula-files-page .lumi-page-header__actions>*{min-height:0}
.lumi-admin-page>.aula-files-page :is(.lumi-page-header__actions,.aula-fb__header-crumbs,.aula-fb__page-tools,.aula-fb__foot,.aula-fb__more,.aula-fb__detail-card) :is(button,a,input,select,textarea,[role=tab]){min-width:0;min-height:0}
.lumi-admin-page>.aula-files-page>.lumi-page-header .lumi-page-header__actions [data-slot="button"],.lumi-admin-page>.aula-files-page .aula-fb__page-tools :is(input,[data-slot="select-trigger"]),.lumi-admin-page>.aula-files-page .aula-fb__foot :is([data-slot="pagination-link"],[data-slot="select-trigger"]){height:var(--aula-fb-control);min-height:var(--aula-fb-control);font-size:var(--aula-fb-font);line-height:var(--lumi-leading-tight)}
.lumi-admin-page>.aula-files-page .aula-fb__page-views{min-height:var(--aula-fb-control)}
.lumi-admin-page>.aula-files-page .aula-fb__page-views .lumi-segmented{height:var(--aula-fb-control);min-height:var(--aula-fb-control)}
.lumi-admin-page>.aula-files-page .aula-fb__page-views .lumi-segmented__option{height:calc(var(--aula-fb-control) - 8px);min-height:calc(var(--aula-fb-control) - 8px);font-size:var(--aula-fb-font);line-height:var(--lumi-leading-tight)}
.aula-fb--page .aula-fb__page-tools,.aula-fb--page .aula-fb__foot{flex:none}
.aula-fb--page .aula-fb__body{min-height:0;overflow:auto;scrollbar-gutter:stable;overscroll-behavior:contain}
.aula-fb--page .aula-fb__state{min-height:min(100%,20rem);padding:var(--lumi-space-6) 0}
.aula-fb--page .aula-fb__state:has(>[data-slot="empty"]){align-items:stretch;min-height:0;padding:0}
.aula-fb--page .aula-fb__items{padding:0}
.aula-fb--page .aula-fb__items--grid{grid-template-columns:repeat(auto-fill,minmax(10rem,1fr));gap:var(--lumi-space-4) var(--lumi-space-3);margin:0}
.aula-fb--page .aula-fb__item{box-sizing:border-box;border:1px solid transparent}
.aula-fb--page .aula-fb__items--grid .aula-fb__item{padding:var(--lumi-space-1);transition:background-color .15s,box-shadow .15s}
.aula-fb--page .aula-fb__items--grid .aula-fb__item:hover{border-color:transparent;background:var(--lumi-hover-bg)}
.aula-fb--page .aula-fb__items--grid .aula-fb__thumb{aspect-ratio:4/3;border-radius:var(--lumi-radius-item);background:color-mix(in oklab,var(--muted) 70%,transparent)}
.aula-fb--page .aula-fb__items--grid .aula-fb__thumb img{object-fit:contain}
.aula-fb--page .aula-fb__items--grid .aula-fb__thumb svg{width:2rem;height:2rem}
.aula-fb--page .aula-fb__items--grid .aula-fb__text{padding:var(--lumi-space-2) 2px var(--lumi-space-1);padding-inline-end:2rem}
.aula-fb--page .aula-fb__items .aula-fb__item[data-active]{border-color:transparent;background:var(--lumi-selected-bg)}
.aula-fb--page .aula-fb__name{font-weight:normal;color:color-mix(in oklab,var(--foreground) 85%,var(--muted-foreground))}
.aula-fb--page .aula-fb__item[data-active] .aula-fb__name{color:var(--foreground)}
.aula-fb--page .aula-fb__items--list .aula-fb__item{border-radius:var(--lumi-radius-control)}
.aula-fb--page .aula-fb__items--list .aula-fb__item+.aula-fb__item{margin-top:0}
.aula-fb--page .aula-fb__items--list .aula-fb__main-btn{min-height:3rem;padding:var(--lumi-space-2);border-radius:0}
.aula-fb--page .aula-fb__items--list .aula-fb__thumb{flex-basis:2.25rem;width:2.25rem;height:2.25rem;background:color-mix(in oklab,var(--muted) 70%,transparent)}
.aula-fb--page .aula-fb__items--list .aula-fb__thumb img{object-fit:contain}
.aula-fb--page .aula-fb__foot{display:block;min-width:0;padding:var(--lumi-space-1) 0;border:0}
.aula-fb--page .aula-fb__foot [data-slot="pagination-controls"]{min-width:0;gap:var(--lumi-space-2) var(--lumi-space-3);font-size:var(--aula-fb-font)}
.lumi-admin-page>.aula-files-page .aula-fb--page .aula-fb__foot [data-slot="pagination-link"]{min-width:var(--aula-fb-control)}
.aula-fb--page .aula-fb__foot [data-slot="pagination-page-size-label"]{flex:0 0 auto;max-width:100%;margin-inline-start:auto}
.aula-fb--page .aula-fb__foot [data-slot="pagination"]{flex:0 1 auto;width:auto;min-width:0;margin-inline:0}
@container (width < 640px){
.aula-fb__detail{width:auto;inset-inline-start:0;pointer-events:auto}
.aula-fb--detail .aula-fb__body{visibility:hidden}
.aula-fb__detail-card{height:100%;border:0;border-radius:0;background:var(--card)}
}
@container (width < 600px){
.aula-fb--page .aula-fb__page-tools [data-slot="filters"][data-layout="inline"] [data-slot="filters-field"][data-widget="search"]{flex:1 1 9rem;width:auto;max-width:none}
.aula-fb--page .aula-fb__foot [data-slot="pagination-controls"]>[data-slot="pagination"]{flex:1 0 100%;justify-content:flex-end}
.aula-fb__col{display:none}
.aula-fb__kind{flex:1 1 7.5rem}
.aula-fb__spacer{display:none}
.aula-fb__page-tools{flex-direction:column;align-items:stretch}
.aula-fb__page-tools>.lumi-filter-bar{flex:0 0 auto;max-width:none}
.aula-fb--page .aula-fb__items--grid{grid-template-columns:repeat(auto-fill,minmax(8.5rem,1fr));gap:var(--lumi-space-3) var(--lumi-space-2)}
}
@media (hover:none){.aula-fb__detail-zoom,.aula-fb__more{opacity:1}}
.aula-fb--picker .aula-fb__main{position:relative}
.aula-fb__tree{box-sizing:border-box;display:flex;flex:0 0 15rem;flex-direction:column;width:15rem;min-width:0;min-height:0;border-inline-end:1px solid color-mix(in oklab,var(--border) 60%,transparent);background:var(--card)}
.aula-fb__tree[hidden]{display:none}
.aula-fb__tree-head{display:flex;align-items:center;justify-content:space-between;gap:var(--lumi-space-2);min-height:2.5rem;padding:var(--lumi-space-1) var(--lumi-space-2) 0 var(--lumi-space-3);color:var(--muted-foreground);font-size:var(--lumi-fs-caption);font-weight:var(--lumi-font-weight-medium)}
.aula-fb__tree-body{flex:1;min-height:0;overflow:auto;overscroll-behavior:contain;padding:var(--lumi-space-2) var(--lumi-space-1)}
.aula-fb__pane{display:flex;flex:1;flex-direction:column;min-width:0;min-height:0}
.aula-fb--picker .aula-fb__sub{min-height:2.25rem;padding:var(--lumi-space-1) var(--lumi-space-3) 0;border-bottom:0;gap:var(--lumi-space-2)}
.aula-fb--picker .aula-fb__sub .aula-fb__count{flex:1;min-width:0;overflow:hidden;text-overflow:ellipsis}
.aula-fb__tree-toggle{display:flex;flex:none}
.aula-fb__tree-toggle[data-open] button{background:var(--lumi-selected-bg)}
.aula-fb[data-fb-narrow] .aula-fb__tree{position:absolute;inset-block:0;inset-inline-start:0;z-index:3;flex:none;width:min(17rem,85%);border-inline-end-color:var(--border);box-shadow:var(--shadow-overlay)}
.aula-fb__scrim{position:absolute;inset:0;z-index:2;background:color-mix(in oklab,var(--background) 55%,transparent)}
@media (prefers-reduced-motion:no-preference){.aula-fb[data-fb-narrow] .aula-fb__tree:not([hidden]),.aula-fb__scrim{animation:aula-fb-fade .14s ease-out}}
@keyframes aula-fb-fade{from{opacity:0}}
`

const KINDS = ['image', 'document', 'video', 'audio', 'other']
const PAGE_SIZE = { page: 30, picker: 24 }
const PAGE_SIZE_OPTIONS = [10, 20, PAGE_SIZE.page, 50, 100]
// A thumbnail is the whole stored image: only small ones load on their own.
const THUMB_MAX_BYTES = 6 * 1024 * 1024
const THUMB_CONCURRENCY = 3
const THUMB_CACHE = 90

const sameIds = (a, b) => a.length === b.length && a.every((id, index) => id === b[index])
const idsOf = list => Array.from(new Set((list ?? []).filter(id => id !== null && id !== undefined && id !== '').map(String)))

function fileIcon(type) {
  const mime = String(type || '').toLowerCase()
  if (mime.startsWith('image/')) return 'image-01'
  if (mime === 'application/pdf') return 'pdf-01'
  if (mime.includes('word') || mime.includes('opendocument.text') || mime.includes('rtf')) return 'doc-01'
  if (mime.includes('sheet') || mime.includes('excel') || mime === 'text/csv') return 'xls-01'
  if (mime.includes('presentation') || mime.includes('powerpoint')) return 'ppt-01'
  if (mime.startsWith('text/')) return 'txt-01'
  if (mime.includes('zip') || mime.includes('compressed') || mime.includes('tar')) return 'zip-01'
  return 'file-01'
}

// Thumbnails of one browser: fetched on sight, a few at a time, each at most
// once per id. A failure stays a failure (no retry loop); every object URL is
// revoked when its file leaves the cache or the browser unmounts.
function createThumbStore(fetchFile, isVerifiedImage) {
  const entries = new Map()
  const listeners = new Map()
  const queue = []
  let running = 0
  let closed = false
  const emit = id => listeners.get(id)?.forEach(listener => listener())
  function pump() {
    while (!closed && running < THUMB_CONCURRENCY && queue.length) {
      const file = queue.shift()
      const id = String(file.id)
      const entry = entries.get(id)
      if (!entry || entry.status !== 'queued') continue
      entry.status = 'loading'
      entry.controller = new AbortController()
      running++
      emit(id)
      Promise.resolve()
        .then(() => fetchFile(file, { signal: entry.controller.signal }))
        .then((blob) => {
          if (closed || entries.get(id) !== entry) return
          if (!isVerifiedImage(blob)) {
            entry.status = 'error'
            return
          }
          entry.url = URL.createObjectURL(blob)
          entry.status = 'ready'
        })
        .catch(() => { if (entries.get(id) === entry) entry.status = 'error' })
        .finally(() => {
          running--
          emit(id)
          pump()
        })
    }
  }
  function release(id) {
    const entry = entries.get(id)
    if (!entry) return
    entry.controller?.abort()
    if (entry.url) URL.revokeObjectURL(entry.url)
    entries.delete(id)
    emit(id)
  }
  return {
    get: id => entries.get(String(id)),
    request(file) {
      const id = String(file.id)
      if (closed || entries.has(id)) return
      entries.set(id, { status: 'queued' })
      queue.push(file)
      pump()
    },
    // A thumbnail gone before its turn gives the slot back.
    forget(id) {
      const entry = entries.get(String(id))
      if (entry?.status === 'queued') entries.delete(String(id))
    },
    subscribe(id, listener) {
      const key = String(id)
      if (!listeners.has(key)) listeners.set(key, new Set())
      listeners.get(key).add(listener)
      return () => {
        const set = listeners.get(key)
        set?.delete(listener)
        if (set && !set.size) listeners.delete(key)
      }
    },
    release: id => release(String(id)),
    prune(keep) {
      if (entries.size <= THUMB_CACHE) return
      for (const [id, entry] of Array.from(entries)) {
        if (!keep.has(id) && entry.status !== 'loading') release(id)
      }
    },
    open() { closed = false },
    close() {
      closed = true
      queue.length = 0
      for (const id of Array.from(entries.keys())) release(id)
    },
  }
}

async function copyText(text, host) {
  if (navigator.clipboard?.writeText && window.isSecureContext) {
    await navigator.clipboard.writeText(text)
    return
  }
  // Fallback inside the browser's own subtree, so a surrounding dialog keeps its focus trap.
  const previous = document.activeElement
  const area = document.createElement('textarea')
  area.value = text
  area.setAttribute('readonly', '')
  area.style.cssText = 'position:absolute;inset-inline-start:-9999px;top:0;opacity:0'
  ;(host ?? document.body).appendChild(area)
  area.select()
  const done = document.execCommand('copy')
  area.remove()
  if (previous && typeof previous.focus === 'function') previous.focus({ preventScroll: true })
  if (!done) throw new Error('copy failed')
}

/**
 * `fileBrowser(runtime)` answers the `FileBrowser` component.
 *
 * - `mode: 'page'`: toolbar, grid by default, media preview or file details;
 *   `initialFileId` opens the file through the authorized show API.
 * - `mode: 'picker'`: compact header (upload, type, search, close), multi-select
 *   across pages and filters, a footer with the count, Cancel and Confirm.
 *   `onConfirm(ids, files)` receives the selected string IDs and the metadata
 *   seen for them. `attachedIds` are shown but cannot be selected.
 */
export function fileBrowser(runtime) {
  const { createElement: h, Fragment, useCallback, useEffect, useId, useLayoutEffect, useMemo, useRef, useState } = runtime.React
  const ui = runtime.ui
  const admin = runtime.admin
  const core = runtime.lumi
  const tools = fileTools(runtime)
  const FilePreview = previewDialog(runtime)
  const FolderDialog = fileFolderDialog(runtime)

  const downloadPath = file => 'files/' + encodeURIComponent(file.id) + '/download'
  const pageLink = id => location.origin + '/admin/system/files?file=' + encodeURIComponent(id)
  const thumbable = (file, canDownload) => canDownload && tools.previewKind(file) === 'image' && file.previewable === true && (typeof file.size !== 'number' || file.size <= THUMB_MAX_BYTES)

  function Thumb({ file, store, eligible }) {
    const ref = useRef(null)
    const [, setVersion] = useState(0)
    const id = String(file.id)
    useEffect(() => {
      if (!eligible) return undefined
      return store.subscribe(id, () => setVersion(value => value + 1))
    }, [store, id, eligible])
    useEffect(() => {
      if (!eligible || store.get(id)) return undefined
      const node = ref.current
      if (!node || typeof IntersectionObserver === 'undefined') {
        store.request(file)
        return undefined
      }
      const observer = new IntersectionObserver((records) => {
        if (records.some(record => record.isIntersecting)) {
          observer.disconnect()
          store.request(file)
        }
      }, { rootMargin: '160px' })
      observer.observe(node)
      return () => {
        observer.disconnect()
        store.forget(id)
      }
      // `file` is read once per id: a renamed file keeps its bytes.
    }, [store, id, eligible])
    const entry = eligible ? store.get(id) : undefined
    const state = entry?.status === 'ready' ? 'ready' : entry && entry.status !== 'error' ? 'loading' : 'idle'
    return h('span', { ref, className: 'aula-fb__thumb', 'data-state': state, 'aria-hidden': true },
      state === 'ready'
        ? h('img', { src: entry.url, alt: '', draggable: false, decoding: 'async' })
        : h(ui.LumiIcon, { name: fileIcon(file.type) }))
  }

  return function FileBrowser(props) {
    const {
      mode = 'page',
      allowUpload = false,
      selectedIds = [],
      attachedIds = [],
      onSelectionChange,
      onClose,
      onConfirm,
      saving = false,
      initialFileId = '',
    } = props
    const picker = mode === 'picker'
    const lumi = core.useLumi()
    const { t, locale } = ui.useUiText()
    const can = core.useAccess()
    const toast = core.useToast()

    const canList = can('system.file.list')
    const canShow = can('system.file.show')
    const canDownload = can('system.file.download')
    const canEdit = can('system.file.edit')
    const canDelete = can('system.file.delete')
    const canCreate = can('system.file.create')

    const tRef = useRef(t)
    tRef.current = t
    const lumiRef = useRef(lumi)
    lumiRef.current = lumi

    const rootRef = useRef(null)
    const bodyRef = useRef(null)
    const inputRef = useRef(null)
    const uploadRef = useRef(null)
    const downloadRef = useRef(null)
    const previewOrigin = useRef(null)
    // Focus that a script restores after a pointer gesture keeps the item's colour, not a ring.
    const pointerUsed = useRef(false)
    const setQuiet = (quiet) => {
      pointerUsed.current = quiet
      rootRef.current?.toggleAttribute('data-fb-quiet', quiet)
    }
    useEffect(() => {
      const onPointer = () => setQuiet(true)
      const onKey = () => setQuiet(false)
      document.addEventListener('pointerdown', onPointer, true)
      document.addEventListener('keydown', onKey, true)
      return () => {
        document.removeEventListener('pointerdown', onPointer, true)
        document.removeEventListener('keydown', onKey, true)
      }
    }, [])
    useEffect(() => () => {
      uploadRef.current?.abort()
      downloadRef.current?.abort()
    }, [])
    const menuRef = useRef(null)
    const focusAfter = useRef(null)
    const known = useRef(new Map())
    const activeRef = useRef(null)

    const [store] = useState(() => createThumbStore(
      (file, options) => tools.fetchMediaBlob(lumiRef.current, downloadPath(file), { ...options, kind: 'image' }),
      blob => tools.verifiedMediaKind(blob) === 'image',
    ))
    useEffect(() => {
      store.open()
      return () => store.close()
    }, [store])

    const [view, setView] = useState(picker ? 'list' : 'grid')
    const [search, setSearch] = useState('')
    const [keyword, setKeyword] = useState('')
    const [filterVersion, resetFilterDraft] = useState(0)
    const [kind, setKind] = useState('')
    const [page, setPage] = useState(1)
    const [libraryPageSize, setLibraryPageSize] = useState(PAGE_SIZE.page)
    const pageSize = picker ? PAGE_SIZE.picker : libraryPageSize
    const [folderId, setFolderId] = useState(0)
    const [directory, setDirectory] = useState(null)
    const directoryRef = useRef(directory)
    directoryRef.current = directory
    const directoryRequest = useRef(null)
    const expandedFolder = useRef(null)
    const [rootFolder, setRootFolder] = useState({ id: 0 })
    const [folderEdit, setFolderEdit] = useState(null)
    const [folderName, setFolderName] = useState('')
    const [folderError, setFolderError] = useState('')
    const [folderBusy, setFolderBusy] = useState(false)
    const folderMutation = useRef(null)
    const folderOrigin = useRef(null)
    const currentFolder = useRef(folderId)
    // Picker folder tree: each loaded branch by parent id, only what file-folders returned.
    const [branches, setBranches] = useState(() => ({}))
    const branchesRef = useRef(branches)
    branchesRef.current = branches
    const [treeExpanded, setTreeExpanded] = useState(['0'])
    const [treeOpen, setTreeOpen] = useState(null)
    const [narrow, setNarrow] = useState(false)
    const branchLoads = useRef(new Map())
    const treeRef = useRef(null)
    const treeToggleRef = useRef(null)
    const treeId = useId() + 'fb-tree'
    const [table, setTable] = useState({ rows: [], total: 0 })
    const [loaded, setLoaded] = useState(false)
    const [fetching, setFetching] = useState(false)
    const [error, setError] = useState('')
    const [reload, setReload] = useState(0)
    // Upload stays hidden until the first page answers whether it is allowed.
    const [uploadAllowed, setUploadAllowed] = useState(null)
    const [uploading, setUploading] = useState(false)
    const [busy, setBusy] = useState('')
    const [cursor, setCursor] = useState(0)
    const [focusTick, setFocusTick] = useState(0)
    const [menu, setMenu] = useState(null)
    const [dialog, setDialog] = useState(null)
    const [renameName, setRenameName] = useState('')
    const [renameError, setRenameError] = useState('')
    const [preview, setPreview] = useState(null)
    const [opened, setOpened] = useState(null)
    const [active, setActive] = useState(null)
    activeRef.current = active

    const attachedKey = idsOf(attachedIds).join('\u0000')
    const attached = useMemo(() => new Set(attachedKey ? attachedKey.split('\u0000') : []), [attachedKey])
    const [selected, setSelected] = useState(() => idsOf(selectedIds).filter(id => !attached.has(id)))
    const selectedRef = useRef(selected)
    selectedRef.current = selected
    const selectedKey = idsOf(selectedIds).join('\u0000')
    useEffect(() => {
      const next = idsOf(selectedIds).filter(id => !attached.has(id))
      if (!sameIds(next, selectedRef.current)) setSelected(next)
    }, [selectedKey, attached])

    const changeSelection = useCallback((next) => {
      const clean = idsOf(next).filter(id => !attached.has(id))
      if (sameIds(clean, selectedRef.current)) return
      selectedRef.current = clean
      setSelected(clean)
      onSelectionChange?.(clean)
    }, [attached, onSelectionChange])

    const remember = (file) => {
      if (file && file.id !== undefined && file.id !== null) known.current.set(String(file.id), file)
    }

    useEffect(() => {
      if (!picker) return undefined
      const timer = setTimeout(() => {
        setKeyword(search.trim())
        setPage(1)
      }, 300)
      return () => clearTimeout(timer)
    }, [search, picker])

    useEffect(() => {
      if (!canList) {
        setLoaded(true)
        return undefined
      }
      const controller = new AbortController()
      directoryRequest.current = controller
      const filters = [{ field: 'folder_id', operator: 'eq', value: String(folderId) }]
      if (keyword) filters.push({ field: 'keyword', operator: 'eq', value: keyword })
      if (kind) filters.push({ field: 'kind', operator: 'eq', value: kind })
      setFetching(true)
      const provider = lumi.getDataProvider()
      Promise.all([
        provider.getList({ resource: 'file-folders', pagination: false, filters: [{ field: 'parent_id', operator: 'eq', value: String(folderId) }], signal: controller.signal }),
        provider.getList({ resource: 'files', pagination: { page, pageSize }, filters, signal: controller.signal }),
      ])
        .then(([folders, result]) => {
          if (controller.signal.aborted || currentFolder.current !== folderId) return
          const rows = result.data ?? []
          const total = result.total ?? 0
          const lastPage = Math.max(1, Math.ceil(total / pageSize))
          if (page > lastPage) {
            setPage(lastPage)
            return
          }
          const extra = folders.raw?.extra
          if (!Array.isArray(folders.data) || !Array.isArray(extra?.breadcrumbs)) throw new Error(tRef.current('system.file.loadFailed', 'Could not load files'))
          setDirectory({ ...extra, children: folders.data.map(folder => ({ ...folder, parent_id: folderId })) })
          if (folderId === 0) setRootFolder({ id: 0, can_create: extra.can_create })
          if (picker) {
            putBranch(String(folderId), folders.data)
            if (expandedFolder.current !== folderId) {
              expandedFolder.current = folderId
              const ancestors = ['0', ...extra.breadcrumbs.slice(0, -1).map(folder => String(folder.id))]
              setTreeExpanded(previous => [...previous, ...ancestors.filter(key => !previous.includes(key))])
            }
          }
          rows.forEach(remember)
          setTable({ rows, total })
          setError('')
          setUploadAllowed(extra.can_upload === true && result.raw?.extra?.can_upload === true)
          setActive(previous => previous ? rows.find(row => String(row.id) === String(previous.id)) ?? previous : previous)
          const keep = new Set(rows.map(row => String(row.id)))
          if (activeRef.current) keep.add(String(activeRef.current.id))
          store.prune(keep)
        })
        .catch((failure) => {
          if (controller.signal.aborted || currentFolder.current !== folderId) return
          setDirectory(null)
          setUploadAllowed(false)
          setTable({ rows: [], total: 0 })
          setError(failure?.message || tRef.current('system.file.loadFailed', 'Could not load files'))
        })
        .finally(() => {
          if (controller.signal.aborted) return
          setFetching(false)
          setLoaded(true)
        })
      return () => controller.abort()
    }, [lumi, store, canList, picker, page, pageSize, keyword, kind, folderId, reload])

    // A shared link (`?file=<id>`) opens its file wherever it sits in the list.
    useEffect(() => {
      if (picker) return undefined
      setActive(null)
      setOpened(null)
      setPreview(null)
      if (!initialFileId) return undefined
      const controller = new AbortController()
      lumi.getDataProvider().getOne({ resource: 'files', id: initialFileId, signal: controller.signal })
        .then((result) => {
          if (controller.signal.aborted || !result?.data) return
          remember(result.data)
          if (result.data.folder_id != null) navigateFolder(result.data.folder_id)
          activate(result.data)
        })
        .catch((failure) => {
          if (!controller.signal.aborted) toast.open({ tone: 'danger', message: failure?.message || tRef.current('system.fileBrowser.openFailed', 'Could not open the file') })
        })
      return () => controller.abort()
    }, [lumi, picker, initialFileId, canDownload])

    useLayoutEffect(() => {
      if (bodyRef.current) bodyRef.current.scrollTop = 0
    }, [picker, page, pageSize, keyword, kind, folderId])

    const rows = table.rows
    const refresh = () => setReload(value => value + 1)
    const showUpload = allowUpload && canCreate && uploadAllowed === true

    const mainButton = index => bodyRef.current?.querySelector('[data-fb-main][data-fb-index="' + index + '"]')
    // Focus that has to wait for the list: a removed file, a new page, a closed detail.
    const queueFocus = (index, now = false) => {
      focusAfter.current = index
      if (now) setFocusTick(value => value + 1)
    }
    useEffect(() => {
      if (focusAfter.current === null || fetching) return
      const index = Math.min(focusAfter.current, rows.length - 1)
      focusAfter.current = null
      const target = index >= 0 ? mainButton(index) : null
      ;(target ?? bodyRef.current)?.focus({ preventScroll: false })
      if (index >= 0) setCursor(index)
    }, [rows, fetching, focusTick])

    useEffect(() => {
      if (cursor > rows.length - 1) setCursor(Math.max(0, rows.length - 1))
    }, [rows.length])

    const kindLabel = {
      '': t('system.fileBrowser.kindAll', 'All types'),
      image: t('system.fileBrowser.kindImage', 'Images'),
      document: t('system.fileBrowser.kindDocument', 'Documents'),
      video: t('system.fileBrowser.kindVideo', 'Video'),
      audio: t('system.fileBrowser.kindAudio', 'Audio'),
      other: t('system.fileBrowser.kindOther', 'Other'),
    }

    const isWritable = file => file.writable === true
    function actionsFor(file) {
      const list = []
      if (!picker) list.push({ key: 'details', label: t('system.fileBrowser.details', 'Details'), icon: 'information-circle' })
      if (canDownload && tools.previewKind(file)) list.push({ key: 'preview', label: t('system.file.preview', 'Preview'), icon: 'view' })
      if (canDownload) list.push({ key: 'download', label: t('system.file.download', 'Download'), icon: 'download' })
      if (canShow) list.push({ key: 'copy', label: t('system.fileBrowser.copyLink', 'Copy link'), icon: 'link-01' })
      if (!picker && canEdit && isWritable(file)) list.push({ key: 'move', label: t('system.fileBrowser.move', 'Move to…'), icon: 'folder-01' })
      if (canEdit && isWritable(file)) list.push({ key: 'rename', label: t('system.file.rename', 'Rename'), icon: 'edit' })
      if (canDelete && isWritable(file)) list.push({ key: 'delete', label: t('system.action.delete', 'Delete'), icon: 'delete-02', tone: 'danger', separatorBefore: list.length > 0 })
      return list
    }

    function restoreFocus(origin) {
      if (!origin) return
      const element = origin.element
      if (element && element.isConnected && rootRef.current?.contains(element)) {
        element.focus({ preventScroll: true })
        return
      }
      const fallback = origin.index !== undefined ? mainButton(origin.index) : null
      ;(fallback ?? bodyRef.current)?.focus({ preventScroll: true })
    }

    useEffect(() => {
      if (preview || !previewOrigin.current) return
      if (previewOrigin.current.pointer) setQuiet(true)
      restoreFocus(previewOrigin.current)
      previewOrigin.current = null
    }, [preview])

    // --- Context menu: right click, the … button, Shift+F10 or the menu key ---

    function openMenu(file, index, point, element) {
      const items = actionsFor(file)
      if (!items.length) return false
      setMenu({ file, index, items, x: point.x, y: point.y, origin: { element, index }, placed: false })
      return true
    }
    function openMenuAt(file, index, element) {
      const rect = element.getBoundingClientRect()
      return openMenu(file, index, { x: rect.left, y: rect.bottom + 4 }, element)
    }
    const menuOrigin = useRef(null)
    menuOrigin.current = menu?.origin ?? null
    function closeMenu(restore) {
      const origin = menuOrigin.current
      setMenu(null)
      if (restore) restoreFocus(origin)
    }

    useLayoutEffect(() => {
      if (!menu || menu.placed) return
      const panel = menuRef.current
      const host = rootRef.current
      if (!panel || !host) return
      const box = panel.getBoundingClientRect()
      const hostBox = host.getBoundingClientRect()
      const margin = 8
      let x = menu.x
      let y = menu.y
      if (x + box.width > window.innerWidth - margin) x = Math.max(margin, window.innerWidth - margin - box.width)
      if (y + box.height > window.innerHeight - margin) y = Math.max(margin, y - box.height - 8)
      // Placed inside the browser, not on the body: a surrounding dialog keeps it in its focus trap.
      setMenu(current => current && { ...current, placed: true, left: x - hostBox.left, top: y - hostBox.top })
    }, [menu])

    useEffect(() => {
      if (menu?.placed) menuRef.current?.querySelector('[role=menuitem]:not(:disabled)')?.focus({ preventScroll: true })
    }, [menu?.placed])

    const menuOpen = Boolean(menu)
    useEffect(() => {
      if (!menuOpen) return undefined
      // Captured on window: an enclosing dialog must not close on this Escape.
      const onKey = (event) => {
        if (event.key === 'Escape') {
          event.preventDefault()
          event.stopPropagation()
          closeMenu(true)
        }
      }
      const outside = (event) => {
        if (!menuRef.current?.contains(event.target)) closeMenu(false)
      }
      const onResize = () => closeMenu(false)
      window.addEventListener('keydown', onKey, true)
      document.addEventListener('pointerdown', outside, true)
      document.addEventListener('scroll', outside, true)
      window.addEventListener('resize', onResize)
      return () => {
        window.removeEventListener('keydown', onKey, true)
        document.removeEventListener('pointerdown', outside, true)
        document.removeEventListener('scroll', outside, true)
        window.removeEventListener('resize', onResize)
      }
    }, [menuOpen])

    function menuKeyDown(event) {
      const items = Array.from(menuRef.current?.querySelectorAll('[role=menuitem]:not(:disabled)') ?? [])
      if (!items.length) return
      const index = items.indexOf(document.activeElement)
      const move = (next) => {
        event.preventDefault()
        items[(next + items.length) % items.length]?.focus()
      }
      if (event.key === 'ArrowDown') move(index + 1)
      else if (event.key === 'ArrowUp') move(index - 1)
      else if (event.key === 'Home') move(0)
      else if (event.key === 'End') move(items.length - 1)
      else if (event.key === 'Tab') {
        event.preventDefault()
        closeMenu(true)
      }
    }

    function choose(key) {
      const current = menu
      if (!current) return
      // Focus returns to the file first, so a dialog opened next gives it back there.
      restoreFocus(current.origin)
      setMenu(null)
      if (current.folder) runFolder(key, current.folder, current.folderOrigin)
      else run(key, current.file, current.index)
    }

    // --- Actions -------------------------------------------------------------

    function openPreview(file) {
      if (!canDownload || !tools.previewKind(file)) return
      const element = document.activeElement
      const index = rows.findIndex(row => String(row.id) === String(file.id))
      previewOrigin.current = { element: rootRef.current?.contains(element) ? element : null, index: Math.max(0, index), pointer: pointerUsed.current }
      if (!picker) {
        setOpened(file)
        setActive(current => current && String(current.id) === String(file.id) ? current : null)
      }
      setPreview(file)
    }

    function run(key, file, index) {
      if (key === 'details') {
        setOpened(file)
        setActive(file)
      }
      else if (key === 'preview') openPreview(file)
      else if (key === 'download') download(file)
      else if (key === 'copy') copyLink(file)
      else if (key === 'rename') {
        setRenameName(file.name ?? '')
        setRenameError('')
        setDialog({ kind: 'rename', file, index })
      }
      else if (key === 'move' && !picker) setDialog({ kind: 'move', file })
      else if (key === 'delete') setDialog({ kind: 'delete', file, index })
    }

    async function download(file) {
      if (busy || downloadRef.current) return
      const controller = new AbortController()
      downloadRef.current = controller
      setBusy('download:' + file.id)
      try {
        const blob = await tools.fetchBlob(lumi, downloadPath(file), { signal: controller.signal })
        controller.signal.throwIfAborted()
        tools.saveBlob(blob, file.name)
      }
      catch (failure) {
        if (!controller.signal.aborted) toast.open({ tone: 'danger', message: failure?.message || t('system.file.downloadFailed', 'Could not download the file') })
      }
      finally {
        if (downloadRef.current === controller) downloadRef.current = null
        if (!controller.signal.aborted) setBusy('')
      }
    }

    async function copyLink(file) {
      try {
        await copyText(pageLink(file.id), rootRef.current)
        toast.open({ tone: 'success', message: t('system.fileBrowser.linkCopied', 'Link copied. It opens only for people who can view files.') })
      }
      catch {
        toast.open({ tone: 'danger', message: t('system.fileBrowser.copyFailed', 'Could not copy the link') })
      }
    }

    async function submitRename() {
      if (busy || dialog?.kind !== 'rename') return
      const name = renameName.trim()
      if (!name) {
        setRenameError(t('system.file.nameRequired', 'Enter a name'))
        return
      }
      const file = dialog.file
      if (name === file.name) {
        setDialog(null)
        return
      }
      setBusy('rename')
      setRenameError('')
      try {
        const result = await lumi.getDataProvider().update({ resource: 'files', id: file.id, variables: { name } })
        const next = { ...file, ...(result?.data ?? {}), name: result?.data?.name ?? name }
        remember(next)
        setTable(previous => ({ ...previous, rows: previous.rows.map(row => String(row.id) === String(file.id) ? { ...row, ...next } : row) }))
        setActive(previous => previous && String(previous.id) === String(file.id) ? { ...previous, ...next } : previous)
        setOpened(previous => previous && String(previous.id) === String(file.id) ? { ...previous, ...next } : previous)
        setDialog(null)
        if (!picker && (keyword || kind)) refresh()
        toast.open({ tone: 'success', message: t('system.file.renamed', 'File renamed') })
      }
      catch (failure) {
        const field = (failure?.errors ?? []).find(item => item?.path === 'name')
        if (field) setRenameError(field.message)
        else toast.open({ tone: 'danger', message: failure?.message || t('system.file.renameFailed', 'Could not rename the file') })
      }
      finally {
        setBusy('')
      }
    }

    async function confirmDelete() {
      if (busy || dialog?.kind !== 'delete') return
      const { file, index } = dialog
      const id = String(file.id)
      setBusy('delete')
      try {
        await lumi.getDataProvider().deleteOne({ resource: 'files', id: file.id })
        setDialog(null)
        toast.open({ tone: 'success', message: t('system.file.deleted', 'File removed') })
        known.current.delete(id)
        store.release(id)
        if (selectedRef.current.includes(id)) changeSelection(selectedRef.current.filter(item => item !== id))
        setActive(previous => previous && String(previous.id) === id ? null : previous)
        setOpened(previous => previous && String(previous.id) === id ? null : previous)
        setPreview(previous => previous && String(previous.id) === id ? null : previous)
        // The removed file's element goes with the reload: land on its neighbour.
        queueFocus(typeof index === 'number' ? index : 0)
        if (rows.length === 1 && page > 1) setPage(value => value - 1)
        else refresh()
      }
      catch (failure) {
        // A file still referenced elsewhere answers with the reason.
        toast.open({ tone: 'danger', message: failure?.message || t('system.file.deleteFailed', 'Could not remove the file') })
      }
      finally {
        setBusy('')
      }
    }

    async function send(files) {
      const list = Array.from(files ?? [])
      if (!showUpload || !list.length || uploadRef.current) return
      const controller = new AbortController()
      uploadRef.current = controller
      setUploading(true)
      const ids = []
      try {
        for (const file of list) {
          const body = await core.sendFile(lumi, file, { url: 'files?folder_id=' + folderId, method: 'POST', fieldName: 'file', signal: controller.signal })
          const data = body?.data
          if (data?.id !== undefined && data?.id !== null) {
            ids.push(String(data.id))
            remember({ writable: true, ...data })
          }
        }
        toast.open({ tone: 'success', message: list.length > 1 ? t('system.file.uploadedMany', '{count} files uploaded', { count: ids.length }) : t('system.file.uploaded', 'File uploaded') })
      }
      catch (failure) {
        if (!controller.signal.aborted) toast.open({ tone: 'danger', message: failure?.message || t('system.file.uploadFailed', 'Could not upload the file') })
      }
      finally {
        uploadRef.current = null
        if (controller.signal.aborted) return
        setUploading(false)
        if (inputRef.current) inputRef.current.value = ''
        if (ids.length) {
          if (picker) changeSelection([...selectedRef.current, ...ids])
          else if (currentFolder.current === folderId && ids.length === 1 && known.current.has(ids[0])) activate(known.current.get(ids[0]))
          setPage(1)
          refresh()
        }
      }
    }

    // --- Items ---------------------------------------------------------------

    function activate(file) {
      const id = String(file.id)
      if (picker) {
        if (attached.has(id)) return
        changeSelection(selectedRef.current.includes(id) ? selectedRef.current.filter(item => item !== id) : [...selectedRef.current, id])
      }
      else if (canDownload && tools.previewKind(file)) openPreview(file)
      else if (!tools.previewKind(file) && tools.mediaCandidate(file)) {
        setPreview(null)
        setActive(null)
        tools.notifyUnavailable(toast, t, file)
      }
      else {
        setOpened(file)
        setActive(file)
      }
    }

    function columns() {
      const items = Array.from(bodyRef.current?.querySelectorAll('[data-fb-main]') ?? [])
      if (view !== 'grid' || items.length < 2) return 1
      const top = items[0].getBoundingClientRect().top
      let count = 0
      for (const item of items) {
        if (Math.abs(item.getBoundingClientRect().top - top) > 2) break
        count++
      }
      return Math.max(1, count)
    }

    function bodyKeyDown(event) {
      const target = event.target
      if (event.key === 'Backspace' && folderId !== 0 && directory && !event.defaultPrevented) {
        event.preventDefault()
        navigateFolder(directory.breadcrumbs.at(-2)?.id ?? 0)
        return
      }
      const isMain = target?.dataset?.fbMain !== undefined
      const moreHost = isMain ? null : target?.closest?.('[data-fb-more]')
      const index = isMain ? Number(target.dataset.fbIndex) : moreHost ? Number(moreHost.dataset.fbMore) : Number.NaN
      if (Number.isNaN(index)) return
      const file = rows[index]
      if (!file) return
      if (event.key === 'ContextMenu' || (event.shiftKey && event.key === 'F10')) {
        event.preventDefault()
        openMenuAt(file, index, target)
        return
      }
      if (!isMain) return
      if (event.key === 'Delete' && canDelete && isWritable(file)) {
        event.preventDefault()
        run('delete', file, index)
        return
      }
      if (event.key === 'F2' && canEdit && isWritable(file)) {
        event.preventDefault()
        run('rename', file, index)
        return
      }
      const span = columns()
      const last = rows.length - 1
      const moves = {
        ArrowRight: Math.min(last, index + 1),
        ArrowLeft: Math.max(0, index - 1),
        ArrowDown: Math.min(last, index + span),
        ArrowUp: Math.max(0, index - span),
        Home: 0,
        End: last,
      }
      if (!(event.key in moves)) return
      event.preventDefault()
      setCursor(moves[event.key])
      mainButton(moves[event.key])?.focus()
    }

    const dateFormat = useMemo(() => {
      try {
        return new Intl.DateTimeFormat(locale, { dateStyle: 'medium', timeStyle: 'short' })
      }
      catch {
        return null
      }
    }, [locale])
    function formatDate(value) {
      if (!value) return ''
      const date = new Date(value)
      if (Number.isNaN(date.getTime())) return ''
      return dateFormat ? dateFormat.format(date) : date.toISOString()
    }

    function checkMark(isSelected, isAttached) {
      return h('span', { className: 'aula-fb__check', 'aria-hidden': true },
        isSelected || isAttached ? h(ui.LumiIcon, { name: 'check' }) : null)
    }

    function renderItem(file, index) {
      const id = String(file.id)
      const isAttached = picker && attached.has(id)
      const isSelected = picker && selected.includes(id)
      const currentFile = active ?? opened
      const isActive = !picker && Boolean(currentFile) && String(currentFile.id) === id
      const showMore = actionsFor(file).length > 0
      const size = tools.bytes(file.size, locale)
      const tabIndex = index === cursor ? 0 : -1
      const extension = /\.([a-z0-9]{1,8})$/i.exec(file.name)?.[1]
      const format = picker ? file.type : (extension || file.type?.split('/')[1] || '').toUpperCase()
      const meta = [format, view === 'grid' ? size : ''].filter(Boolean).join(' · ')
      const attachedText = t('system.fileBrowser.attached', 'Attached')
      return h('li', {
        key: id,
        className: 'aula-fb__item',
        'data-selected': isSelected || undefined,
        'data-active': isActive || undefined,
        'data-disabled': isAttached || undefined,
        onContextMenu: (event) => {
          if (openMenu(file, index, { x: event.clientX, y: event.clientY }, mainButton(index))) {
            event.preventDefault()
            setCursor(index)
          }
        },
      },
      h('button', {
        type: 'button',
        className: 'aula-fb__main-btn',
        'data-fb-main': '',
        'data-fb-index': index,
        tabIndex,
        title: file.name,
        'aria-label': isAttached ? file.name + ', ' + attachedText : file.name,
        'aria-pressed': picker ? isSelected : undefined,
        'aria-current': isActive ? 'true' : undefined,
        'aria-disabled': isAttached || undefined,
        onFocus: () => setCursor(index),
        onClick: () => activate(file),
      },
      view === 'list' && picker ? checkMark(isSelected, isAttached) : null,
      h(Thumb, { file, store, eligible: thumbable(file, canDownload) }),
      view === 'grid' && picker ? checkMark(isSelected, isAttached) : null,
      h('span', { className: 'aula-fb__text' },
        h('span', { className: 'aula-fb__name' }, file.name),
        h('span', { className: 'aula-fb__meta' },
          isAttached ? h('span', { className: 'aula-fb__tag' }, attachedText) : null,
          meta ? h('span', null, meta) : null)),
      view === 'list' ? h('span', { className: 'aula-fb__col aula-fb__col--size' }, size) : null,
      view === 'list' ? h('span', { className: 'aula-fb__col aula-fb__col--date' }, formatDate(file.created_at)) : null),
      showMore
        ? h('span', { className: 'aula-fb__more', 'data-fb-more': index },
            h(ui.LumiButton, {
              label: t('system.fileBrowser.moreFor', 'More actions for {name}', { name: file.name }),
              icon: 'more-horizontal',
              appearance: 'ghost',
              size: 'sm',
              shape: 'square',
              tabIndex,
              'aria-haspopup': 'menu',
              'aria-expanded': Boolean(menu && String(menu.file.id) === id),
              onClick: () => {
                const host = bodyRef.current?.querySelector('[data-fb-more="' + index + '"]')
                if (host) openMenuAt(file, index, host.querySelector('button') ?? host)
                setCursor(index)
              },
            }))
        : null)
    }

    // --- Regions -------------------------------------------------------------

    const uploadButton = showUpload
      ? h(Fragment, null,
          h('input', { ref: inputRef, className: 'aula-fb__file', type: 'file', multiple: true, tabIndex: -1, 'aria-hidden': true, onChange: event => send(event.target.files) }),
          h(ui.LumiButton, {
            label: t('system.file.upload', 'Upload'),
            icon: 'upload',
            appearance: 'brand',
            size: picker ? 'sm' : 'md',
            loading: uploading,
            disabled: uploading,
            onClick: () => { if (!uploadRef.current) inputRef.current?.click() },
          }))
      : null

    const kindSelect = h('div', { className: 'aula-fb__kind' },
      h(ui.LumiSelect, {
        value: kind || 'all',
        size: picker ? 'sm' : 'md',
        ariaLabel: t('system.fileBrowser.kind', 'File type'),
        options: [{ value: 'all', label: kindLabel[''] }, ...KINDS.map(value => ({ value, label: kindLabel[value] }))],
        onChange: (value) => {
          setKind(!value || value === 'all' ? '' : String(value))
          setPage(1)
        },
      }))

    const searchInput = h('div', { className: 'aula-fb__search' },
      h(ui.LumiInput, {
        type: 'search',
        value: search,
        clearable: true,
        size: picker ? 'sm' : 'md',
        autoFocus: picker,
        placeholder: t('system.file.search', 'Search by name'),
        ariaLabel: t('system.file.search', 'Search by name'),
        onChange: setSearch,
      }))

    const pickerHeader = picker && h('div', { className: 'aula-fb__bar' },
          uploadButton,
          kindSelect,
          searchInput,
          onClose
            ? h(ui.LumiButton, { className: 'aula-fb__close', label: t('system.fileBrowser.close', 'Close'), icon: 'close', appearance: 'ghost', size: 'sm', shape: 'square', disabled: saving, onClick: onClose })
            : null)

    const clearFilters = () => {
      if (!picker) resetFilterDraft(n => n + 1)
      setKind('')
      setSearch('')
      setKeyword('')
      setPage(1)
    }
    function navigateFolder(id) {
      const next = Number(id)
      if (!Number.isSafeInteger(next) || next < 0 || next === currentFolder.current) return
      currentFolder.current = next
      setFolderId(next)
      setDirectory(null)
      setTable({ rows: [], total: 0 })
      setLoaded(false)
      setUploadAllowed(false)
      setError('')
      setActive(null)
      setOpened(null)
      setPreview(null)
      setMenu(null)
      setPage(1)
      setCursor(0)
    }
    function putBranch(key, list) {
      const children = []
      for (const folder of list) {
        const id = Number(folder?.id)
        if (!Number.isSafeInteger(id) || id <= 0 || typeof folder.name !== 'string') continue
        children.push({ ...folder, id: String(id), parent_id: Number(key) })
      }
      const next = { ...branchesRef.current, [key]: children }
      branchesRef.current = next
      setBranches(next)
    }

    function loadBranch(node, preserveOpen = false) {
      const key = String(node.value)
      branchLoads.current.get(key)?.abort()
      const controller = new AbortController()
      branchLoads.current.set(key, controller)
      return lumiRef.current.getDataProvider().getList({ resource: 'file-folders', pagination: false, filters: [{ field: 'parent_id', operator: 'eq', value: key }], signal: controller.signal })
        .then((result) => {
          if (controller.signal.aborted) throw new DOMException('Aborted', 'AbortError')
          if (!Array.isArray(result?.data)) throw new Error(tRef.current('system.fileBrowser.treeFailed', 'Could not load subfolders'))
          putBranch(key, result.data)
          if (key === '0') setRootFolder({ id: 0, can_create: result.raw?.extra?.can_create })
        })
        .catch((failure) => {
          if (!controller.signal.aborted) {
            if (!preserveOpen) setTreeExpanded(previous => previous.filter(item => item !== key))
            toast.open({ tone: 'danger', message: failure?.message || tRef.current('system.fileBrowser.treeFailed', 'Could not load subfolders') })
          }
          throw failure
        })
        .finally(() => {
          if (branchLoads.current.get(key) === controller) branchLoads.current.delete(key)
        })
    }

    useEffect(() => () => {
      for (const controller of branchLoads.current.values()) controller.abort()
      branchLoads.current.clear()
    }, [])

    useLayoutEffect(() => {
      const node = rootRef.current
      if (!picker || !node || typeof ResizeObserver === 'undefined') return undefined
      const measure = () => setNarrow(node.clientWidth < 600)
      measure()
      const observer = new ResizeObserver(measure)
      observer.observe(node)
      return () => observer.disconnect()
    }, [picker])
    // A changed breakpoint returns to its default: a side column when wide, a closed drawer when narrow.
    useEffect(() => setTreeOpen(null), [narrow])

    const treeShown = picker && canList && (treeOpen ?? !narrow)
    const drawer = treeShown && narrow
    const focusTreeToggle = () => treeToggleRef.current?.querySelector('button')?.focus({ preventScroll: true })
    function closeTree(restore) {
      setTreeOpen(false)
      if (restore) requestAnimationFrame(focusTreeToggle)
    }

    useEffect(() => {
      if (!drawer) return undefined
      treeRef.current?.querySelector('[role=treeitem][tabindex="0"]')?.focus({ preventScroll: true })
      // Captured on window: the surrounding picker must not close on this Escape.
      const onKey = (event) => {
        if (event.key !== 'Escape' || event.defaultPrevented || !treeRef.current?.contains(event.target) || event.target.closest('[data-folder-rename], .lumi-tree__editor, .lumi-tree__action-panel')) return
        event.preventDefault()
        event.stopPropagation()
        closeTree(true)
      }
      window.addEventListener('keydown', onKey, true)
      return () => window.removeEventListener('keydown', onKey, true)
    }, [drawer])

    const folderPermissions = { create: canCreate, rename: canEdit, delete: canDelete }
    const folderActions = folder => folderActionKeys(folder, folderPermissions).map(key => ({
      key,
      label: key === 'create' ? t('system.folderActions.newChild', 'New subfolder') : key === 'rename' ? t('system.file.rename', 'Rename') : t('system.action.delete', 'Delete'),
      icon: key === 'create' ? 'folder-01' : key === 'rename' ? 'edit' : 'delete-02',
      tone: key === 'delete' ? 'danger' : undefined,
      disabled: saving || folderBusy,
    }))
    function restoreFolderFocus() {
      requestAnimationFrame(() => {
        const origin = folderOrigin.current
        if (origin?.isConnected) origin.focus({ preventScroll: true })
        else (treeRef.current?.querySelector('[role=treeitem][tabindex="0"]') ?? bodyRef.current)?.focus({ preventScroll: true })
      })
    }
    function runFolder(key, folder, origin) {
      if (saving || folderMutation.current || !folderActionKeys(folder, folderPermissions).includes(key)) return
      setFolderError('')
      if (key === 'create') setDialog({ kind: 'create-folder', folder })
      else if (key === 'rename') {
        setFolderName(folder.name)
        setFolderEdit({ folder, origin })
      }
      else if (key === 'delete') setDialog({ kind: 'delete-folder', folder })
    }
    function openFolderMenu(folder, origin, event) {
      const items = folderActions(folder)
      if (saving || folderMutation.current || folderEdit || !items.length) return
      event.preventDefault()
      event.stopPropagation()
      const element = event.currentTarget.closest('[role=treeitem]') ?? event.currentTarget.querySelector('button') ?? event.currentTarget
      folderOrigin.current = element
      const box = element.getBoundingClientRect()
      setMenu({ folder, folderOrigin: origin, file: folder, items, x: event.clientX || box.left, y: event.clientY || box.bottom, origin: { element }, placed: false })
    }
    function cancelFolderEdit() {
      if (folderMutation.current) return
      setFolderEdit(null)
      setFolderError('')
      restoreFolderFocus()
    }
    useEffect(() => {
      if (!folderEdit) return undefined
      const frame = requestAnimationFrame(() => rootRef.current?.querySelector('[data-folder-rename] input')?.focus())
      return () => cancelAnimationFrame(frame)
    }, [folderEdit])
    useEffect(() => () => folderMutation.current?.abort(), [])
    async function commitFolder(folder, operation, name) {
      if (saving || folderMutation.current || !folderActionKeys(folder, folderPermissions).includes(operation)) throw new Error(t('system.folderActions.unavailable', 'This folder action is not available.'))
      const controller = new AbortController()
      folderMutation.current = controller
      setFolderBusy(true)
      try {
        await lumi.getDataProvider().custom({
          url: operation === 'create' ? 'file-folders' : 'file-folders/' + encodeURIComponent(folder.id),
          method: operation === 'create' ? 'POST' : operation === 'delete' ? 'DELETE' : 'PATCH',
          ...(operation === 'delete' ? {} : { payload: operation === 'create' ? { parent_id: Number(folder.id), name } : { name } }),
          signal: controller.signal,
        })
        if (controller.signal.aborted) return
        const key = String(folder.id)
        if (operation === 'create') {
          if (branchesRef.current[key] !== undefined && key !== String(currentFolder.current)) await loadBranch({ value: key }, true).catch(() => {})
        }
        else {
          const parent = String(folder.parent_id ?? 0)
          branchLoads.current.get(parent)?.abort()
          branchLoads.current.delete(parent)
          directoryRequest.current?.abort()
          if (operation === 'delete') {
            const removed = removeFolderBranches(branchesRef.current, key)
            for (const id of removed.removed) { branchLoads.current.get(id)?.abort(); branchLoads.current.delete(id) }
            branchesRef.current = removed.branches
            setBranches(removed.branches)
            setTreeExpanded(previous => previous.filter(id => !removed.removed.has(id)))
            const inside = removed.removed.has(String(currentFolder.current)) || directoryRef.current?.breadcrumbs.some(row => String(row.id) === key)
            if (inside) navigateFolder(parent)
            else setDirectory(previous => previous ? { ...previous, children: previous.children.filter(row => String(row.id) !== key) } : previous)
          }
          else {
            const next = renameFolderBranches(branchesRef.current, key, name)
            branchesRef.current = next
            setBranches(next)
            setDirectory(previous => previous ? { ...previous,
              children: previous.children.map(row => String(row.id) === key ? { ...row, name } : row),
              breadcrumbs: previous.breadcrumbs.map(row => String(row.id) === key ? { ...row, name } : row),
            } : previous)
          }
        }
        refresh()
        toast.open({ tone: 'success', message: operation === 'create' ? t('system.folderDialog.created', 'Folder created') : operation === 'delete' ? t('system.folderActions.deleted', 'Folder deleted') : t('system.folderActions.renamed', 'Folder renamed') })
      }
      catch (failure) {
        if (!controller.signal.aborted) throw new Error(failure?.errors?.find(item => item?.path === 'name')?.message || failure?.message || t('system.folderActions.failed', 'Could not update the folder. Try again.'))
      }
      finally {
        if (folderMutation.current === controller) folderMutation.current = null
        if (!controller.signal.aborted) setFolderBusy(false)
      }
    }
    async function mutateFolder(deleting = false) {
      const folder = deleting ? dialog?.folder : folderEdit?.folder
      if (!folder || folderMutation.current) return
      const name = folderName.trim()
      if (!deleting && !name) { setFolderError(t('system.folderDialog.nameRequired', 'Enter a folder name')); return }
      if (!deleting && name === folder.name) { cancelFolderEdit(); return }
      setFolderError('')
      try {
        await commitFolder(folder, deleting ? 'delete' : 'rename', name)
        if (deleting) setDialog(null)
        else setFolderEdit(null)
        restoreFolderFocus()
      }
      catch (failure) { setFolderError(failure.message) }
    }
    function folderEditor(folder, origin) {
      if (folderEdit?.origin !== origin || String(folderEdit.folder.id) !== String(folder.id)) return null
      return h('form', {
        className: 'aula-fb__folder-editor', 'data-folder-rename': folder.id,
        onSubmit: event => { event.preventDefault(); event.stopPropagation(); void mutateFolder() },
        onClick: event => event.stopPropagation(),
        onKeyDown: event => {
          event.stopPropagation()
          if (event.key === 'Escape') { event.preventDefault(); cancelFolderEdit() }
        },
      },
      h(ui.LumiInput, { value: folderName, onChange: value => { setFolderName(value); setFolderError('') }, autoFocus: true, size: 'sm', disabled: folderBusy, invalid: Boolean(folderError), ariaLabel: t('system.folderDialog.name', 'Folder name') }),
      h('div', { className: 'aula-fb__folder-edit-buttons' },
        h(ui.LumiButton, { type: 'submit', label: t('system.action.save', 'Save'), appearance: 'ghost', size: 'sm', loading: folderBusy, disabled: saving || !folderName.trim() }),
        h(ui.LumiButton, { type: 'button', label: t('system.action.cancel', 'Cancel'), appearance: 'ghost', size: 'sm', disabled: folderBusy, onClick: cancelFolderEdit })),
      folderError ? h('span', { className: 'aula-fb__folder-error', role: 'alert' }, folderError) : null)
    }
    function folderMore(folder, origin) {
      const items = folderActions(folder)
      if (!items.length || (folderEdit?.origin === origin && String(folderEdit.folder.id) === String(folder.id))) return null
      return h('span', {
        className: origin === 'page' ? 'aula-fb__more' : 'aula-fb__folder-more',
        onClick: event => event.stopPropagation(), onKeyDown: event => event.stopPropagation(),
        onPointerDown: event => { folderOrigin.current = event.currentTarget.querySelector('button') },
        onFocus: event => { if (event.currentTarget.contains(event.target)) folderOrigin.current = event.target },
      }, h(ui.LumiMenu, {
        'data-testid': 'folder-more-' + folder.id,
        label: t('system.folderActions.actionsFor', 'Folder actions for {name}', { name: folder.name }),
        icon: 'more-horizontal', appearance: 'ghost', size: 'sm', shape: 'square', align: 'end', items,
        onSelect: key => runFolder(key, folder, origin),
      }))
    }

    const rootLabel = t('system.fileBrowser.root', 'Root')
    const treeItems = useMemo(() => {
      const build = (key, path) => {
        const list = branches[key]
        if (list === undefined) return undefined
        return list.filter(folder => !path.has(folder.id)).map(folder => ({
          value: folder.id, label: folder.name, folder, icon: 'folder-01', children: build(folder.id, new Set(path).add(folder.id)),
        }))
      }
      return [{ value: '0', label: rootLabel, folder: { ...rootFolder, name: rootLabel }, icon: 'home-01', children: build('0', new Set(['0'])) }]
    }, [branches, rootLabel, rootFolder])
    // Only loaded branches show open; one still loading keeps its place until it answers.
    const shownExpanded = treeExpanded.filter(key => branches[key] !== undefined)

    const treePanel = picker && canList
      ? h('aside', {
          ref: treeRef,
          id: treeId,
          className: 'aula-fb__tree',
          'data-fb-tree': '',
          hidden: !treeShown,
          role: drawer ? 'dialog' : undefined,
          'aria-modal': drawer ? 'true' : undefined,
          'aria-label': t('system.fileBrowser.folders', 'Folders'),
        },
        drawer
          ? h('div', { className: 'aula-fb__tree-head' },
              h('span', null, t('system.fileBrowser.folders', 'Folders')),
              h(ui.LumiButton, { label: t('system.fileBrowser.hideFolders', 'Hide folders'), icon: 'close', appearance: 'ghost', size: 'sm', shape: 'square', onClick: () => closeTree(true) }))
          : null,
        h('div', { className: 'aula-fb__tree-body' },
          h(ui.LumiTree, {
            items: treeItems,
            value: String(folderId),
            expandedValue: shownExpanded,
            size: 'sm',
            ariaLabel: t('system.fileBrowser.folders', 'Folders'),
            onLoadChildren: loadBranch,
            nodeActions: {
              isRoot: node => String(node.value) === '0',
              canCreate: node => !saving && folderActionKeys(node.folder, folderPermissions).includes('create'),
              canRename: node => !saving && folderActionKeys(node.folder, folderPermissions).includes('rename'),
              canDelete: node => !saving && folderActionKeys(node.folder, folderPermissions).includes('delete'),
              create: (node, name) => commitFolder(node.folder, 'create', name),
              rename: (node, name) => commitFolder(node.folder, 'rename', name),
              remove: node => commitFolder(node.folder, 'delete'),
            },
            onExpandedChange: (next) => {
              const now = new Set(next.map(String))
              const before = new Set(shownExpanded)
              setTreeExpanded(previous => [
                ...previous.filter(key => !before.has(key) || now.has(key)),
                ...[...now].filter(key => !previous.includes(key)),
              ])
            },
            onChange: (value) => {
              if (value === null || value === undefined) return
              navigateFolder(value)
              if (narrow) closeTree(true)
            },
          })))
      : null
    const treeToggle = picker && canList
      ? h('span', { ref: treeToggleRef, className: 'aula-fb__tree-toggle', 'data-open': treeShown || undefined },
          h(ui.LumiButton, {
            label: treeShown ? t('system.fileBrowser.hideFolders', 'Hide folders') : t('system.fileBrowser.showFolders', 'Show folders'),
            icon: 'folder-tree', appearance: 'ghost', size: 'sm', shape: 'square',
            'aria-expanded': treeShown, 'aria-controls': treeId,
            onClick: () => {
              if (treeShown && treeRef.current?.contains(document.activeElement)) focusTreeToggle()
              setTreeOpen(!treeShown)
            },
          }))
      : null

    const pageTitle = t('system.fileBrowser.title', 'File library')
    const folderTrail = directory?.breadcrumbs ?? (folderId ? [{ id: folderId, name: t('system.fileBrowser.folder', 'Folder') }] : [])
    const pageCrumbs = [{ key: '0', label: pageTitle }, ...folderTrail.map(folder => ({ key: String(folder.id), label: folder.name }))]
    const currentFolderLabel = folderId === 0 ? rootLabel : pageCrumbs.at(-1).label
    const pageActions = h(Fragment, null, uploadButton,
      canCreate && directory?.can_create === true && h(ui.LumiButton, {
        label: t('system.fileBrowser.newFolder', 'New folder'), icon: 'folder-01', appearance: 'outline',
        onClick: () => { folderOrigin.current = document.activeElement; setDialog({ kind: 'create-folder', folder: { id: folderId, name: currentFolderLabel } }) },
      }))
    const fileCount = picker && loaded && canList ? h('span', { className: 'aula-fb__count', 'aria-live': 'polite' }, t('system.fileBrowser.total', '{count} files', { count: table.total })) : null
    const viewSwitch = h(admin.LumiSegmented, {
      value: view, ariaLabel: t('system.fileBrowser.view', 'View'),
      options: [{ value: 'grid', label: t('system.fileBrowser.viewGrid', 'Grid') }, { value: 'list', label: t('system.fileBrowser.viewList', 'List') }],
      onChange: setView,
    })
    const subbar = picker ? h('div', { className: 'aula-fb__sub' },
      treeToggle,
      fileCount ?? h('span', { className: 'aula-fb__count' }), viewSwitch)
      : h('div', { className: 'aula-fb__page-tools' },
          h(admin.LumiFilterBar, {
            key: filterVersion,
            applyMode: 'immediate', inline: true,
            schema: { layout: 'inline', fields: [
              { field: 'kind', label: t('system.fileBrowser.kind', 'File type'), widget: 'select', options: KINDS.map(value => ({ value, label: kindLabel[value] })) },
              { field: 'keyword', label: t('system.file.search', 'Search by name'), widget: 'search', placeholder: t('system.file.search', 'Search by name') },
            ] },
            value: { ...(kind && { kind }), ...(keyword && { keyword }) },
            onChange: change => {
              const values = Array.isArray(change) ? Object.fromEntries(change.map(({ field, value }) => [field, value])) : change
              if (!Object.keys(values).length) resetFilterDraft(n => n + 1)
              setKind(KINDS.includes(values.kind) ? values.kind : '')
              setKeyword(String(values.keyword ?? ''))
              setPage(1)
            },
          }),
          h('div', { className: 'aula-fb__page-views' }, viewSwitch))

    function content() {
      if (!canList) {
        return h('div', { className: 'aula-fb__state' }, h(admin.LumiEmptyState, {
          kind: 'permission',
          surface: picker ? 'plain' : 'card',
          compact: picker,
          title: t('system.fileBrowser.noAccess', 'You cannot view the file library'),
          reason: t('system.fileBrowser.noAccessReason', 'Viewing files needs the file list permission'),
          nextStep: t('system.fileBrowser.noAccessNext', 'Ask an administrator for access'),
        }))
      }
      if (!loaded) {
        return h('div', { className: 'aula-fb__state', role: 'status' }, h(ui.LumiSpinner, { label: t('system.file.loading', 'Loading files') }))
      }
      if (error && !rows.length) {
        return h('div', { className: 'aula-fb__state' }, h(admin.LumiEmptyState, {
          kind: 'error',
          surface: picker ? 'plain' : 'card',
          compact: picker,
          title: t('system.file.loadFailed', 'Could not load files'),
          reason: error,
          nextStep: t('system.file.retryHint', 'Check the connection, then try again'),
          actionLabel: t('system.file.retry', 'Try again'),
          onAction: refresh,
        }))
      }
      const folders = picker ? [] : directory?.children ?? []
      if (!rows.length && !folders.length) {
        const surface = picker ? 'plain' : 'dashed'
        return h('div', { className: 'aula-fb__state' }, h(admin.LumiEmptyState, keyword || kind
          ? { kind: 'empty', surface, compact: picker, title: t('system.file.noMatch', 'No files match'), reason: t('system.fileBrowser.noMatchHint', 'Try another name or file type'), actionLabel: t('system.fileBrowser.clearFilters', 'Clear filters'), onAction: clearFilters }
          : { kind: 'empty', surface, compact: picker, title: t('system.file.empty', 'No files yet'), reason: showUpload ? t('system.file.emptyHint', 'Upload a file to start') : '' }))
      }
      return h('ul', { className: 'aula-fb__items aula-fb__items--' + view, 'aria-label': t('system.files', 'Files') },
        folders.map(folder => h('li', {
          className: 'aula-fb__item', key: 'folder:' + folder.id, 'data-folder-id': folder.id,
          onContextMenu: event => openFolderMenu(folder, 'page', event),
          onKeyDown: event => { if (event.key === 'ContextMenu' || (event.shiftKey && event.key === 'F10')) openFolderMenu(folder, 'page', event) },
        },
        folderEditor(folder, 'page') ?? h('button', { className: 'aula-fb__main-btn', 'data-fb-folder': folder.id, type: 'button', title: folder.name, 'aria-label': folder.name, onClick: () => navigateFolder(folder.id) },
          h('span', { className: 'aula-fb__thumb', 'aria-hidden': true }, h(ui.LumiIcon, { name: 'folder-01' })),
          h('span', { className: 'aula-fb__text' }, h('span', { className: 'aula-fb__name' }, folder.name),
            h('span', { className: 'aula-fb__meta' }, t('system.fileBrowser.folder', 'Folder')))),
        folderMore(folder, 'page'))),
        rows.map(renderItem))
    }

    function detailPanel() {
      if (picker || !active) return null
      const file = active
      const id = String(file.id)
      const index = rows.findIndex(row => String(row.id) === id)
      const at = index >= 0 ? index : undefined
      const close = () => {
        setActive(null)
        queueFocus(index >= 0 ? index : 0, true)
      }
      const extension = /\.([a-z0-9]{1,8})$/i.exec(file.name)?.[1]
      const format = (extension || file.type?.split('/')[1] || '').toUpperCase()
      const facts = [format, tools.bytes(file.size, locale)].filter(Boolean).join(' · ')
      const created = formatDate(file.created_at)
      const canPreview = canDownload && Boolean(tools.previewKind(file))
      const extra = actionsFor(file)
        .filter(item => item.key === 'rename' || item.key === 'move' || item.key === 'delete')
        .map((item, position) => ({ ...item, separatorBefore: position > 0 && item.tone === 'danger' }))
      const openExtra = () => {
        const element = rootRef.current?.querySelector('[data-fb-detail-more] button')
        if (!element) return
        const rect = element.getBoundingClientRect()
        setMenu({ file, index: at, items: extra, x: rect.left, y: rect.bottom + 4, origin: { element, index: at }, placed: false, detail: true })
      }
      const settle = (node) => {
        if (!node || node.dataset.fbFor === id) return
        node.dataset.fbFor = id
        const body = bodyRef.current
        const focused = document.activeElement
        if (!body || getComputedStyle(body).visibility !== 'hidden') return
        if (!focused || focused === document.body || body.contains(focused)) node.querySelector('[data-fb-detail-close] button')?.focus({ preventScroll: true })
      }
      return h('aside', {
        ref: settle,
        className: 'aula-fb__detail',
        'aria-label': t('system.fileBrowser.details', 'Details'),
        onKeyDown: (event) => {
          if (event.key !== 'Escape' || event.defaultPrevented) return
          event.preventDefault()
          event.stopPropagation()
          close()
        },
      },
      h('div', { className: 'aula-fb__detail-card' },
        h('header', { className: 'aula-fb__detail-head' },
          h('h2', { title: file.name }, file.name),
          h('span', { 'data-fb-detail-close': '' },
            h(ui.LumiButton, { label: t('system.fileBrowser.closeDetails', 'Close details'), icon: 'close', appearance: 'ghost', size: 'sm', shape: 'square', onClick: close })),
          facts || created
            ? h('p', { className: 'aula-fb__detail-meta' },
                facts ? h('span', { title: file.type || undefined }, facts) : null,
                created ? h('span', null, h('span', null, t('system.field.created_at', 'Created')), h('time', { dateTime: file.created_at }, created)) : null)
            : null),
        canDownload || canShow || extra.length
          ? h('div', { className: 'aula-fb__detail-actions' },
              canPreview
                ? h(ui.LumiButton, { label: t('system.file.preview', 'Preview'), icon: 'view', appearance: 'outline', size: 'sm', onClick: () => openPreview(file) })
                : null,
              canDownload
                ? h(ui.LumiButton, {
                    label: t('system.file.download', 'Download'),
                    icon: 'download',
                    appearance: 'solid',
                    size: 'sm',
                    loading: busy === 'download:' + file.id,
                    disabled: Boolean(busy),
                    onClick: () => download(file),
                  })
                : null,
              canShow
                ? h(ui.LumiButton, { label: t('system.fileBrowser.copyLink', 'Copy link'), icon: 'link-01', appearance: 'outline', size: 'sm', onClick: () => copyLink(file) })
                : null,
              extra.length
                ? h('span', { className: 'aula-fb__detail-more', 'data-fb-detail-more': '' },
                    h(ui.LumiButton, {
                      label: t('system.fileBrowser.moreFor', 'More actions for {name}', { name: file.name }),
                      icon: 'more-horizontal',
                      appearance: 'ghost',
                      size: 'sm',
                      shape: 'square',
                      'aria-haspopup': 'menu',
                      'aria-expanded': Boolean(menu?.detail),
                      onClick: openExtra,
                    }))
                : null)
          : null))
    }

    function menuPanel() {
      if (!menu) return null
      return h('div', {
        ref: menuRef,
        role: 'menu',
        className: 'lumi-glass-panel aula-fb__menu',
        'aria-label': t('system.fileBrowser.actionsFor', 'Actions for {name}', { name: menu.file.name }),
        style: menu.placed ? { left: menu.left, top: menu.top } : { left: 0, top: 0, visibility: 'hidden' },
        onKeyDown: menuKeyDown,
        onContextMenu: event => event.preventDefault(),
      },
      menu.items.map(item => h(Fragment, { key: item.key },
        item.separatorBefore ? h('div', { className: 'aula-fb__menu-sep', role: 'separator' }) : null,
        h('button', {
          type: 'button',
          role: 'menuitem',
          tabIndex: -1,
          className: 'aula-fb__menu-item',
          'data-tone': item.tone,
          disabled: (item.key === 'download' && Boolean(busy)) || undefined,
          onClick: () => choose(item.key),
        }, h(ui.LumiIcon, { name: item.icon }), h('span', null, item.label)))))
    }

    function dialogs() {
      if (!dialog) return null
      if ((!picker && dialog.kind === 'move') || dialog.kind === 'create-folder') {
        return h(FolderDialog, { action: dialog, folderId: dialog.folder?.id ?? folderId, onClose: () => setDialog(null), onComplete: () => {
          if (dialog.kind === 'move') { setOpened(null); setActive(null) }
          setDialog(null)
          if (dialog.kind === 'create-folder') {
            const parent = String(dialog.folder?.id ?? folderId)
            if (picker && branchesRef.current[parent] !== undefined && parent !== String(currentFolder.current)) void loadBranch({ value: parent }, true).catch(() => {})
            restoreFolderFocus()
          }
          refresh()
        } })
      }
      if (dialog.kind === 'delete-folder') {
        return h(ui.LumiDialog, {
          open: true, size: 'sm', tone: 'danger',
          title: t('system.folderActions.deleteTitle', 'Delete folder?'),
          description: t('system.folderActions.deleteNotice', 'Delete “{name}”? Only empty folders can be deleted. This cannot be undone.', { name: dialog.folder.name }),
          confirmText: t('system.action.delete', 'Delete'), cancelText: t('system.action.cancel', 'Cancel'), loading: folderBusy,
          onConfirm: () => mutateFolder(true),
          onCancel: () => { if (!folderMutation.current) { setDialog(null); setFolderError(''); restoreFolderFocus() } },
        }, folderError ? h(ui.LumiAlert, { tone: 'danger', message: folderError }) : null)
      }
      if (dialog.kind === 'delete') {
        return h(ui.LumiDialog, {
          open: true,
          size: 'sm',
          tone: 'danger',
          title: t('system.file.deleteTitle', 'Remove this file?'),
          description: t('system.fileBrowser.deleteNotice', '“{name}” will be removed. Only files no longer used anywhere can be removed.', { name: dialog.file.name }),
          confirmText: t('system.action.delete', 'Delete'),
          cancelText: t('system.action.cancel', 'Cancel'),
          loading: busy === 'delete',
          onConfirm: confirmDelete,
          onCancel: () => setDialog(null),
        })
      }
      return h(ui.LumiDialog, {
        open: true,
        size: 'sm',
        title: t('system.file.renameTitle', 'Rename file'),
        confirmText: t('system.action.save', 'Save'),
        cancelText: t('system.action.cancel', 'Cancel'),
        loading: busy === 'rename',
        onConfirm: submitRename,
        onCancel: () => setDialog(null),
      },
      // Enter in the field saves; Escape is the dialog's cancel.
      h('form', { className: 'aula-fb__form', onSubmit: (event) => { event.preventDefault(); submitRename() } },
        h(ui.LumiFormField, { label: t('system.file.name', 'Name'), required: true, error: renameError || undefined },
          h(ui.LumiInput, {
            value: renameName,
            autoFocus: true,
            placeholder: dialog.file.name,
            invalid: Boolean(renameError),
            ariaLabel: t('system.file.name', 'Name'),
            onChange: (value) => {
              setRenameName(value)
              setRenameError('')
            },
          }))))
    }

    const turnPage = (next) => {
      setPage(next)
      queueFocus(0)
    }
    const showPager = picker ? table.total > pageSize : table.total > PAGE_SIZE_OPTIONS[0] || pageSize !== PAGE_SIZE.page
    const pager = showPager
      ? h(ui.LumiPagination, {
          page, pageSize, total: table.total, variant: picker ? 'simple' : undefined,
          pageSizeOptions: picker ? undefined : PAGE_SIZE_OPTIONS,
          showTotal: picker ? undefined : true, disabled: fetching,
          ariaLabel: t('system.file.pages', 'Pages of files'), onPageChange: turnPage,
          onPageSizeChange: picker ? undefined : next => {
            setLibraryPageSize(next)
            setPage(1)
            setCursor(0)
          },
        })
      : null

    const footer = picker
      ? h('footer', { className: 'aula-fb__foot' },
          h('span', { className: 'aula-fb__selected', 'aria-live': 'polite' },
            selected.length
              ? t('system.fileBrowser.selectedCount', '{count} selected', { count: selected.length })
              : t('system.fileBrowser.selectHint', 'Select files to attach')),
          selected.length
            ? h(ui.LumiButton, { label: t('system.fileBrowser.clearSelection', 'Clear'), appearance: 'ghost', size: 'sm', disabled: saving, onClick: () => changeSelection([]) })
            : null,
          pager,
          h(ui.LumiButton, { label: t('system.action.cancel', 'Cancel'), appearance: 'outline', size: 'sm', disabled: saving, onClick: onClose }),
          h(ui.LumiButton, {
            label: selected.length ? t('system.fileBrowser.confirmCount', 'Confirm ({count})', { count: selected.length }) : t('system.fileBrowser.confirm', 'Confirm'),
            appearance: 'brand',
            size: 'sm',
            loading: saving,
            disabled: !selected.length || saving || uploading,
            onClick: () => onConfirm?.(selectedRef.current, selectedRef.current.map(id => known.current.get(id)).filter(Boolean)),
          }))
      : pager
        ? h('footer', { className: 'aula-fb__foot' }, pager)
        : null

    const alertBar = error && rows.length ? h('div', { className: 'aula-fb__alert' }, h(ui.LumiAlert, { tone: 'danger', message: error })) : null
    const body = h('div', {
      ref: bodyRef,
      className: 'aula-fb__body',
      tabIndex: -1,
      'aria-busy': fetching ? 'true' : undefined,
      onKeyDown: bodyKeyDown,
    }, content())
    const browser = h('section', {
      ref: rootRef,
      className: ['aula-fb', 'aula-fb--' + (picker ? 'picker' : 'page'), !picker && active ? 'aula-fb--detail' : ''].filter(Boolean).join(' '),
      'data-fb-narrow': picker && narrow ? '' : undefined,
      'aria-label': picker ? t('system.fileBrowser.pickerLabel', 'Choose files') : t('system.files', 'Files'),
    },
    h('style', { href: 'aula-file-browser', precedence: 'default' }, STYLE),
    pickerHeader,
    picker ? null : subbar,
    !picker && alertBar,
    h('div', { className: 'aula-fb__main' },
      treePanel,
      drawer ? h('div', { className: 'aula-fb__scrim', 'aria-hidden': true, onClick: () => closeTree(true) }) : null,
      picker
        ? h('div', { className: 'aula-fb__pane', inert: drawer || undefined }, subbar, alertBar, body)
        : body,
      detailPanel()),
    footer,
    menuPanel(),
    dialogs(),
    preview
      ? h(FilePreview, {
          file: preview,
          sourceKey: downloadPath(preview),
          load: options => tools.fetchMediaBlob(lumi, downloadPath(preview), options),
          description: [preview.type, tools.bytes(preview.size, locale)].filter(Boolean).join(' · '),
          onDownload: canDownload ? item => item.url ? tools.saveUrl(item.url, preview.name) : download(preview) : undefined,
          onUnavailable: () => { setPreview(null); tools.notifyUnavailable(toast, t, preview) },
          onClose: () => setPreview(null),
        })
      : null)

    const pageHeader = folderId === 0
      ? h(admin.LumiPageHeader, { title: pageTitle, actions: pageActions })
      : h('header', { className: 'lumi-page-header aula-fb__page-header' },
          h('div', { className: 'lumi-page-header__copy' },
            h('div', { className: 'lumi-page-header__title-row' },
              h('h1', { className: 'sr-only' }, pageCrumbs.map(item => item.label).join(' / ')),
              h(ui.LumiBreadcrumb, {
                className: 'aula-fb__header-crumbs',
                items: pageCrumbs,
                'aria-label': t('system.fileBrowser.location', 'Location'),
                onSelect: navigateFolder,
              }))),
          h('div', { className: 'lumi-page-header__actions' }, pageActions))

    return picker ? browser : h(Fragment, null, pageHeader, browser)
  }
}
