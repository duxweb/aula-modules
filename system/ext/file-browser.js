// The file library, shared by the Files page (`mode: 'page'`) and by the
// attachment picker (`mode: 'picker'`). Every byte goes through the signed API
// client: thumbnails, previews and downloads are fetched as blobs and their
// object URLs stay local to this tab; a copied link names the admin page, never
// a token or a blob. Built from Lumi components; the layout rules use Lumi's
// theme tokens.
import { fileFolderDialog } from './file-folder-dialog.js'
import { folderActionKeys, renameFolderItem, removeFolderItem } from './file-folder-tools.js'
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
.aula-fb__file{display:none}
.aula-fb__sub{display:flex;align-items:center;gap:var(--lumi-space-3);min-height:2.5rem;padding:var(--lumi-space-1) var(--lumi-space-4);border-bottom:1px solid var(--border)}
.aula-fb__count{color:var(--muted-foreground);font-size:var(--lumi-fs-caption);white-space:nowrap}
.aula-fb__alert{padding:var(--lumi-space-3) var(--lumi-space-4) 0}
.aula-fb__main{position:relative;display:flex;flex:1;min-width:0;min-height:0}
.aula-fb__sidebar{box-sizing:border-box;display:flex;flex:0 0 13.5rem;flex-direction:column;width:13.5rem;min-width:0;min-height:0;border-inline-end:1px solid color-mix(in oklab,var(--border) 60%,transparent);background:var(--card)}
.aula-fb__sidebar[hidden]{display:none}
.aula-fb__sidebar-head{display:flex;align-items:center;justify-content:space-between;gap:var(--lumi-space-2);min-height:2.5rem;padding:var(--lumi-space-1) var(--lumi-space-2) var(--lumi-space-1) var(--lumi-space-3);border-bottom:1px solid color-mix(in oklab,var(--border) 60%,transparent)}
.aula-fb__sidebar-title{color:var(--muted-foreground);font-size:var(--lumi-fs-caption);font-weight:var(--lumi-font-weight-normal);letter-spacing:.01em}
.aula-fb__sidebar-actions{display:flex;align-items:center;gap:2px;flex:none}
.aula-fb__sidebar-body{flex:1;min-height:0;overflow:auto;overscroll-behavior:contain;padding:var(--lumi-space-2)}
.aula-fb__cat-list{display:flex;flex-direction:column;gap:2px;margin:0;padding:0;list-style:none}
.aula-fb__cat{position:relative;display:flex;align-items:center;gap:2px;min-width:0;min-height:2.125rem;border-radius:var(--lumi-radius-control);transition:background-color .15s}
.aula-fb__cat:hover{background:var(--lumi-hover-bg)}
.aula-fb__cat[data-active]{background:var(--lumi-selected-bg)}
.aula-fb__cat-btn{all:unset;box-sizing:border-box;display:flex;flex:1;align-items:center;gap:var(--lumi-space-2);min-width:0;min-height:2.125rem;padding:0 var(--lumi-space-2);border-radius:inherit;color:var(--muted-foreground);font-size:var(--lumi-fs-label);font-weight:var(--lumi-font-weight-normal);cursor:pointer;-webkit-tap-highlight-color:transparent}
.aula-fb__cat-btn:focus-visible{outline:2px solid var(--ring);outline-offset:-2px}
.aula-fb__cat[data-active] .aula-fb__cat-btn{color:var(--foreground)}
.aula-fb__cat-icon{display:flex;flex:none;color:var(--muted-foreground)}
.aula-fb__cat-icon svg{width:1rem;height:1rem}
.aula-fb__cat[data-active] .aula-fb__cat-icon{color:var(--foreground)}
.aula-fb__cat-label{flex:1;min-width:0;overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
.aula-fb__cat-actions{display:flex;align-items:center;gap:1px;flex:none;padding-inline-end:2px;opacity:0;transition:opacity .15s}
.aula-fb__cat:hover .aula-fb__cat-actions,.aula-fb__cat:focus-within .aula-fb__cat-actions{opacity:1}
.aula-fb__cat-sep{height:1px;margin:var(--lumi-space-2) var(--lumi-space-1);background:color-mix(in oklab,var(--border) 70%,transparent)}
.aula-fb__sidebar-error{display:flex;flex-direction:column;gap:var(--lumi-space-2);padding:var(--lumi-space-2);color:var(--lumi-text-danger);font-size:var(--lumi-fs-caption)}
.aula-fb__sidebar-toggle{display:flex;flex:none}
.aula-fb__sidebar-toggle[data-open] button{background:var(--lumi-selected-bg)}
.aula-fb__pane{position:relative;display:flex;flex:1;flex-direction:column;min-width:0;min-height:0}
.aula-fb__body{position:relative;display:flex;flex-direction:column;flex:1;min-width:0;min-height:0;overflow:auto;outline:none}
.aula-fb--picker .aula-fb__body{min-height:15rem}
.aula-fb__body[aria-busy=true]>.aula-fb__items{opacity:.6;transition:opacity .15s}
.aula-fb__state{flex:1;display:flex;align-items:center;justify-content:center;min-height:0;padding:var(--lumi-space-4)}
.aula-fb__items{flex:none;margin:0;padding:var(--lumi-space-3);list-style:none}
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
.aula-fb__check{position:absolute;top:var(--lumi-space-2);inset-inline-end:var(--lumi-space-2);display:flex;align-items:center;justify-content:center;width:1.125rem;height:1.125rem;border:1.5px solid color-mix(in oklab,var(--foreground) 35%,transparent);border-radius:var(--lumi-radius-item);background:color-mix(in oklab,var(--card) 88%,transparent);color:var(--primary-foreground)}
.aula-fb__check svg{width:.75rem;height:.75rem}
.aula-fb__item[data-selected] .aula-fb__check{border-color:var(--primary);background:var(--primary)}
.aula-fb__item[data-disabled] .aula-fb__check{border-color:var(--border);background:var(--muted);color:var(--muted-foreground)}
.aula-fb__items--list .aula-fb__check{position:static;flex:0 0 auto}
.aula-fb__select-btn{all:unset;box-sizing:border-box;position:absolute;top:var(--lumi-space-2);inset-inline-end:var(--lumi-space-2);z-index:1;display:flex;align-items:center;justify-content:center;width:1.25rem;height:1.25rem;border:1.5px solid color-mix(in oklab,var(--foreground) 38%,transparent);border-radius:var(--lumi-radius-item);background:color-mix(in oklab,var(--card) 88%,transparent);color:var(--primary-foreground);cursor:pointer;opacity:0;transition:opacity .15s,border-color .15s,background-color .15s}
.aula-fb__select-btn svg{width:.75rem;height:.75rem}
.aula-fb__select-btn:focus-visible{outline:2px solid var(--ring);outline-offset:2px}
.aula-fb__select-btn[aria-checked="true"]{border-color:var(--primary);background:var(--primary)}
.aula-fb__item:hover .aula-fb__select-btn,.aula-fb__item:focus-within .aula-fb__select-btn,.aula-fb__item[data-selected] .aula-fb__select-btn,.aula-fb--selecting .aula-fb__select-btn{opacity:1}
.aula-fb__items--list .aula-fb__item{display:flex;align-items:center}
.aula-fb__items--list .aula-fb__select-btn{position:static;flex:0 0 auto;margin-inline-start:var(--lumi-space-2);opacity:.45}
.aula-fb__items--list .aula-fb__item:hover .aula-fb__select-btn,.aula-fb__items--list .aula-fb__item:focus-within .aula-fb__select-btn,.aula-fb__items--list .aula-fb__item[data-selected] .aula-fb__select-btn,.aula-fb--selecting .aula-fb__items--list .aula-fb__select-btn{opacity:1}
.aula-fb__batch-bar{position:absolute;inset-inline:var(--lumi-space-4);bottom:var(--lumi-space-4);z-index:3;display:flex;justify-content:center;pointer-events:none}
.aula-fb__batch-card{pointer-events:auto;width:min(100%,44rem);padding:var(--lumi-space-2) var(--lumi-space-3);border:1px solid var(--border);border-radius:var(--lumi-radius-panel);background:var(--popover,var(--card));box-shadow:var(--shadow-overlay)}
.aula-fb--selecting .aula-fb__items{padding-bottom:4.5rem}
.aula-fb__name{display:block;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;font-size:var(--lumi-fs-label);font-weight:var(--lumi-font-weight-normal)}
.aula-fb__meta{display:flex;align-items:center;gap:var(--lumi-space-2);margin-top:2px;overflow:hidden;color:var(--muted-foreground);font-size:var(--lumi-fs-caption);white-space:nowrap}
.aula-fb__meta>span{overflow:hidden;text-overflow:ellipsis}
.aula-fb__tag{flex:0 0 auto;padding:0 var(--lumi-space-1);border-radius:var(--lumi-radius-item);background:var(--muted);color:var(--muted-foreground);font-size:var(--lumi-fs-caption)}
.aula-fb__folder-editor{display:flex;flex:1;min-width:0;flex-direction:column;gap:var(--lumi-space-1);padding:var(--lumi-space-1);white-space:normal}
.aula-fb__folder-edit-buttons{display:flex;gap:var(--lumi-space-1);flex-wrap:wrap}
.aula-fb__folder-error{color:var(--lumi-text-danger);font-size:var(--lumi-fs-caption);overflow-wrap:anywhere}
.aula-fb__more{opacity:.75}
.aula-fb__item:hover .aula-fb__more,.aula-fb__item:focus-within .aula-fb__more{opacity:1}
.aula-fb__foot{display:flex;align-items:center;gap:var(--lumi-space-2);flex-wrap:wrap;padding:var(--lumi-space-2) var(--lumi-space-4);border-top:1px solid var(--border)}
.aula-fb--picker .aula-fb__foot{padding:var(--lumi-space-2) var(--lumi-space-3)}
.aula-fb__selected{flex:1;min-width:0;color:var(--muted-foreground);font-size:var(--lumi-fs-label)}
.aula-fb__detail{position:absolute;inset-block:0;inset-inline-end:0;z-index:2;display:flex;flex-direction:column;width:min(22rem,100%);padding:var(--lumi-space-3);pointer-events:none}
.aula-fb__detail-card{box-sizing:border-box;display:flex;flex-direction:column;gap:var(--lumi-space-4);max-height:100%;min-height:0;padding:var(--lumi-space-4);overflow:auto;overscroll-behavior:contain;border:1px solid var(--border);border-radius:var(--lumi-radius-panel);background:var(--popover,var(--card));box-shadow:var(--shadow-overlay);color:var(--card-foreground,var(--foreground));pointer-events:auto}
.aula-fb__detail-head{display:grid;grid-template-columns:minmax(0,1fr) auto;gap:var(--lumi-space-1) var(--lumi-space-2);align-items:start}
.aula-fb__detail-head h2{display:-webkit-box;margin:0;padding-top:.3rem;overflow:hidden;-webkit-box-orient:vertical;-webkit-line-clamp:4;font-size:var(--lumi-fs-section);font-weight:var(--lumi-font-weight-semibold);line-height:var(--lumi-leading-tight);overflow-wrap:anywhere}
.aula-fb__detail-meta{grid-column:1/-1;display:flex;flex-wrap:wrap;gap:0 var(--lumi-space-3);margin:0;color:var(--muted-foreground);font-size:var(--lumi-fs-caption);line-height:var(--lumi-leading-body)}
.aula-fb__detail-meta time{color:var(--foreground)}
.aula-fb__detail-meta span+time{margin-inline-start:var(--lumi-space-1)}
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
.aula-fb__sidebar-section{padding:var(--lumi-space-2) var(--lumi-space-2) var(--lumi-space-1);color:var(--muted-foreground);font-size:var(--lumi-fs-caption);font-weight:var(--lumi-font-weight-normal);letter-spacing:.015em}
.aula-fb__sidebar-foot{margin-top:auto;display:flex;flex-direction:column;gap:var(--lumi-space-1);padding:var(--lumi-space-3) var(--lumi-space-4);border-top:1px solid var(--border);color:var(--muted-foreground);font-size:var(--lumi-fs-caption);font-variant-numeric:tabular-nums}
.aula-fb__sidebar-foot-count{color:var(--foreground)}
.aula-fb__dropzone{position:absolute;inset:var(--lumi-space-3);z-index:4;display:flex;flex-direction:column;align-items:center;justify-content:center;gap:var(--lumi-space-2);border:1.5px dashed var(--primary);border-radius:var(--lumi-radius-panel);background:color-mix(in oklab,var(--card) 88%,transparent);backdrop-filter:blur(4px);color:var(--foreground);font-size:var(--lumi-fs-body);pointer-events:none}
.aula-fb__dropzone svg{width:1.5rem;height:1.5rem;color:var(--primary)}
.aula-fb__skel-card{display:flex;flex-direction:column;overflow:hidden;border:1px solid var(--border);border-radius:var(--lumi-radius-panel);background:var(--card)}
.aula-fb__skel-thumb{width:100%;aspect-ratio:16/10;background:var(--lumi-surface-subtle)}
.aula-fb__skel-body{display:flex;flex-direction:column;gap:var(--lumi-space-2);padding:var(--lumi-space-2) var(--lumi-space-3)}
.aula-fb__skel-line{height:.75rem;border-radius:var(--lumi-radius-item);background:var(--lumi-surface-subtle)}
.aula-fb__skel-line--short{width:55%;height:.625rem}
.aula-fb--page{gap:0;border:0;border-radius:0;background:transparent;box-shadow:none;overflow:visible}
.aula-fb--page .aula-fb__main{align-items:stretch;gap:var(--lumi-space-5)}
.aula-fb--page .aula-fb__sidebar{flex:0 0 13rem;width:13rem;border:0;border-radius:0;background:transparent;overflow:visible}
.aula-fb--page .aula-fb__sidebar-head{height:auto;min-height:1.75rem;padding:0 var(--lumi-space-1) 0 .625rem;margin-bottom:var(--lumi-space-2);border-bottom:0}
.aula-fb--page .aula-fb__sidebar-body{padding:0}
.aula-fb--page .aula-fb__sidebar-section{display:flex;align-items:center;min-height:1.5rem;padding:0 .625rem;margin:var(--lumi-space-1) 0 var(--lumi-space-2)}
.aula-fb--page .aula-fb__cat-sep{height:1px;margin:var(--lumi-space-3) .625rem;background:color-mix(in oklab,var(--border) 55%,transparent)}
.aula-fb--page .aula-fb__cat-btn{padding:0 .625rem;gap:.625rem;font-size:var(--lumi-fs-body)}
.aula-fb--page .aula-fb__cat:hover{background:color-mix(in oklab,var(--sidebar-accent) 55%,transparent)}
.aula-fb--page .aula-fb__cat[data-active]{background:var(--sidebar-accent)}
.aula-fb--page .aula-fb__pane{gap:0;border:1px solid var(--border);border-radius:var(--lumi-radius-panel);background:var(--card);overflow:hidden}
.aula-fb__page-tools{display:flex;align-items:center;justify-content:space-between;gap:var(--lumi-space-3);flex-wrap:wrap;min-height:3.5rem;padding:var(--lumi-space-2) var(--lumi-space-4);border-bottom:1px solid color-mix(in oklab,var(--border) 65%,transparent);background:transparent;min-width:0}
.aula-fb__page-tools-start{display:flex;align-items:center;gap:var(--lumi-space-2);flex:1 1 auto;min-width:0}
.aula-fb__page-heading{margin:0;color:var(--foreground);font-size:var(--lumi-fs-body);font-weight:var(--lumi-font-weight-medium,500);letter-spacing:-.01em;overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
.aula-fb__page-count{color:var(--muted-foreground);font-size:var(--lumi-fs-caption);font-variant-numeric:tabular-nums;white-space:nowrap}
.aula-fb__page-kind-pill{all:unset;box-sizing:border-box;display:inline-flex;align-items:center;gap:var(--lumi-space-1);height:1.5rem;padding:0 var(--lumi-space-2);border-radius:var(--lumi-radius-item);background:var(--lumi-surface-subtle);color:var(--foreground);font-size:var(--lumi-fs-caption);cursor:pointer;transition:background-color var(--lumi-duration-fast,120ms) ease}
.aula-fb__page-kind-pill:hover{background:var(--lumi-hover-bg)}
.aula-fb__page-kind-pill:focus-visible{outline:2px solid var(--ring);outline-offset:2px}
.aula-fb__page-kind-pill svg{width:.75rem;height:.75rem;color:var(--muted-foreground)}
.aula-fb__page-views{display:flex;align-items:center;gap:var(--lumi-space-2);flex:0 0 auto;margin-inline-start:auto}
.aula-fb__page-search{width:15rem;min-width:10rem}
.aula-fb__search-icon{display:inline-flex;align-items:center;color:var(--muted-foreground)}
.aula-fb__search-icon svg{width:.875rem;height:.875rem}
.aula-fb__view-switch{display:inline-flex;align-items:center;gap:2px;height:var(--lumi-control-md,2.25rem);padding:3px;border:1px solid var(--border);border-radius:var(--lumi-radius-control);background:var(--lumi-surface-subtle)}
.aula-fb__view-switch [data-slot="tooltip-trigger"]{display:inline-flex;height:100%}
.aula-fb__view-btn{all:unset;box-sizing:border-box;display:inline-flex;align-items:center;justify-content:center;width:1.875rem;height:100%;border-radius:calc(var(--lumi-radius-control) - 3px);color:var(--muted-foreground);cursor:pointer;transition:background-color 120ms ease,color 120ms ease}
.aula-fb__view-btn:hover{background:var(--lumi-hover-bg);color:var(--foreground)}
.aula-fb__view-btn[aria-pressed="true"]{background:var(--lumi-selected-bg);color:var(--foreground)}
.aula-fb__view-btn:focus-visible{outline:2px solid var(--ring);outline-offset:-1px}
.aula-fb__view-btn svg{width:1rem;height:1rem}
.aula-fb--picker .aula-fb__view-switch{height:var(--lumi-control-sm,2rem);padding:2px}
.aula-fb--picker .aula-fb__view-btn{width:1.625rem}
.aula-fb--picker .aula-fb__view-btn svg{width:.9375rem;height:.9375rem}
.aula-fb--page .aula-fb__alert{padding:var(--lumi-space-3) var(--lumi-space-4) 0}
.lumi-admin-page:has(>.aula-files-page){display:flex;flex-direction:column;height:100%;min-height:0}
.lumi-admin-page:has(>.aula-files-page .aula-fb--page .aula-fb__foot){padding-block-end:var(--lumi-space-1)}
.aula-files-page{--aula-fb-control:var(--lumi-control-md,2.25rem);--aula-fb-font:var(--lumi-fs-control);flex:1;min-height:0}
.lumi-admin-page>.aula-files-page .lumi-page-header__actions>*{min-height:0}
.lumi-admin-page>.aula-files-page :is(.lumi-page-header__actions,.aula-fb__page-tools,.aula-fb__foot,.aula-fb__more,.aula-fb__detail-card,.aula-fb__sidebar) :is(button,a,input,select,textarea,[role=tab]){min-width:0;min-height:0}
.aula-fb--page .aula-fb__page-tools,.aula-fb--page .aula-fb__foot{flex:none}
.aula-fb--page .aula-fb__body{min-height:0;overflow:auto;overscroll-behavior:contain}
.aula-fb--page .aula-fb__state{flex:1;min-height:0;padding:var(--lumi-space-6) var(--lumi-space-4)}
.aula-fb--page .aula-fb__state:has(>[data-slot="empty"]){align-items:center;min-height:100%;padding:var(--lumi-space-6) var(--lumi-space-4)}
.aula-fb--page .aula-fb__items{padding:var(--lumi-space-4)}
.aula-fb--page .aula-fb__items--grid{grid-template-columns:repeat(auto-fill,minmax(12.25rem,1fr));gap:var(--lumi-space-4);margin:0}
.aula-fb--page .aula-fb__item{box-sizing:border-box}
.aula-fb--page .aula-fb__items--grid .aula-fb__item{padding:0;border:1px solid var(--border);border-radius:var(--lumi-radius-panel);background:var(--card);overflow:hidden;transition:border-color var(--lumi-duration-fast,120ms) ease,transform var(--lumi-duration-fast,120ms) ease,box-shadow var(--lumi-duration-fast,120ms) ease}
.aula-fb--page .aula-fb__items--grid .aula-fb__item:hover{border-color:color-mix(in oklab,var(--foreground) 24%,var(--border));transform:translateY(-1px);box-shadow:var(--lumi-shadow-sm)}
.aula-fb--page .aula-fb__items--grid .aula-fb__thumb{aspect-ratio:16/10;border-radius:0;border-bottom:1px solid color-mix(in oklab,var(--border) 60%,transparent);background:var(--lumi-surface-subtle)}
.aula-fb--page .aula-fb__items--grid .aula-fb__thumb img{object-fit:cover;transition:transform 220ms var(--lumi-ease-out,cubic-bezier(.16,1,.3,1))}
.aula-fb--page .aula-fb__items--grid .aula-fb__item:hover .aula-fb__thumb img{transform:scale(1.02)}
.aula-fb--page .aula-fb__items--grid .aula-fb__thumb svg{width:2rem;height:2rem}
.aula-fb--page .aula-fb__items--grid .aula-fb__text{padding:var(--lumi-space-2) var(--lumi-space-3);padding-inline-end:2.25rem}
.aula-fb--page .aula-fb__items--grid .aula-fb__more{inset-inline-end:var(--lumi-space-1);bottom:var(--lumi-space-2)}
.aula-fb--page .aula-fb__items .aula-fb__item[data-active]{border-color:color-mix(in oklab,var(--foreground) 28%,var(--border));background:var(--lumi-selected-bg)}
.aula-fb--page .aula-fb__items--grid .aula-fb__item[data-selected]{border-color:var(--primary);box-shadow:0 0 0 1px color-mix(in oklab,var(--primary) 35%,transparent);background:var(--lumi-selected-bg)}
.aula-fb--page .aula-fb__name{font-weight:var(--lumi-font-weight-normal);color:var(--foreground)}
.aula-fb--page .aula-fb__meta{font-variant-numeric:tabular-nums}
.aula-fb--page .aula-fb__items--list{padding:var(--lumi-space-2) var(--lumi-space-3)}
.aula-fb--page .aula-fb__items--list .aula-fb__item{border:1px solid transparent;border-radius:var(--lumi-radius-control)}
.aula-fb--page .aula-fb__items--list .aula-fb__item+.aula-fb__item{margin-top:2px}
.aula-fb--page .aula-fb__items--list .aula-fb__main-btn{min-height:3rem;padding:var(--lumi-space-2);border-radius:0}
.aula-fb--page .aula-fb__items--list .aula-fb__thumb{flex-basis:2.25rem;width:2.25rem;height:2.25rem;background:var(--lumi-surface-subtle)}
.aula-fb--page .aula-fb__items--list .aula-fb__thumb img{object-fit:cover}
.aula-fb--page .aula-fb__foot{display:block;min-width:0;padding:var(--lumi-space-2) var(--lumi-space-4);border-top:1px solid var(--border);background:var(--card)}
.aula-fb--page .aula-fb__foot [data-slot="pagination-controls"]{min-width:0;gap:var(--lumi-space-2) var(--lumi-space-3);font-size:var(--aula-fb-font)}
.aula-fb--page .aula-fb__foot [data-slot="pagination-page-size-label"]{flex:0 0 auto;max-width:100%;margin-inline-start:auto}
.aula-fb--page .aula-fb__foot [data-slot="pagination"]{flex:0 1 auto;width:auto;min-width:0;margin-inline:0}
.aula-fb--picker .aula-fb__sub{min-height:2.25rem;padding:var(--lumi-space-1) var(--lumi-space-3) 0;border-bottom:0;gap:var(--lumi-space-2)}
.aula-fb--picker .aula-fb__sub .aula-fb__count{flex:1;min-width:0;overflow:hidden;text-overflow:ellipsis}
.aula-fb--page[data-fb-narrow] .aula-fb__main{gap:0}
.aula-fb[data-fb-narrow] .aula-fb__sidebar{position:absolute;inset-block:0;inset-inline-start:0;z-index:3;flex:none;width:min(16rem,85%);border:0;border-inline-end:1px solid var(--border);border-radius:var(--lumi-radius-panel) 0 0 var(--lumi-radius-panel);padding:var(--lumi-space-2);background:var(--card);box-shadow:var(--shadow-overlay)}
.aula-fb__scrim{position:absolute;inset:0;z-index:2;background:color-mix(in oklab,var(--background) 55%,transparent)}
@media (prefers-reduced-motion:no-preference){.aula-fb[data-fb-narrow] .aula-fb__sidebar:not([hidden]),.aula-fb__scrim{animation:aula-fb-fade .14s ease-out}}
@keyframes aula-fb-fade{from{opacity:0}}
@container (width < 640px){
.aula-fb__detail{width:auto;inset-inline-start:0;pointer-events:auto}
.aula-fb--detail .aula-fb__body{visibility:hidden}
.aula-fb__detail-card{height:100%;border:0;border-radius:0;background:var(--card)}
}
@container (width < 600px){
.aula-fb__page-search{flex:1 1 9rem;width:auto}
.aula-fb--page .aula-fb__foot [data-slot="pagination-controls"]>[data-slot="pagination"]{flex:1 0 100%;justify-content:flex-end}
.aula-fb__col{display:none}
.aula-fb__kind{flex:1 1 7.5rem}
.aula-fb__page-tools{flex-direction:column;align-items:stretch}
.aula-fb__page-views{margin-inline-start:0;width:100%}
.aula-fb--page .aula-fb__items--grid{grid-template-columns:repeat(auto-fill,minmax(9.5rem,1fr));gap:var(--lumi-space-3)}
}
@media (hover:none){.aula-fb__more,.aula-fb__cat-actions,.aula-fb__select-btn{opacity:1}}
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
 * - `mode: 'page'`: left category sidebar + right toolbar, grid/list files,
 *   media preview or file details; `initialFileId` opens the file through the
 *   authorized show API.
 * - `mode: 'picker'`: compact header (upload, type, search, close), left
 *   category sidebar + right multi-select files across pages and filters,
 *   footer with the count, Cancel and Confirm.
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

    const [view, setView] = useState('grid')
    const [search, setSearch] = useState('')
    const [keyword, setKeyword] = useState('')
    const [filterVersion, resetFilterDraft] = useState(0)
    const [kind, setKind] = useState('')
    const [page, setPage] = useState(1)
    const [libraryPageSize, setLibraryPageSize] = useState(PAGE_SIZE.page)
    const pageSize = picker ? PAGE_SIZE.picker : libraryPageSize

    // Flat category selection: 'all' (all files), 0 (uncategorized), or category ID (>0).
    const [category, setCategory] = useState('all')
    const currentCategory = useRef(category)
    currentCategory.current = category
    const [categories, setCategories] = useState([])
    const [rootCaps, setRootCaps] = useState({ can_create: false, can_upload: false, can_move_in: false })
    const [categoryError, setCategoryError] = useState('')
    const [categoryReload, setCategoryReload] = useState(0)

    const [folderEdit, setFolderEdit] = useState(null)
    const [folderName, setFolderName] = useState('')
    const [folderError, setFolderError] = useState('')
    const [folderBusy, setFolderBusy] = useState(false)
    const folderMutation = useRef(null)
    const folderOrigin = useRef(null)

    const [sidebarOpen, setSidebarOpen] = useState(null)
    const [narrow, setNarrow] = useState(false)
    const sidebarRef = useRef(null)
    const sidebarToggleRef = useRef(null)
    const sidebarId = useId() + 'fb-sidebar'

    const [table, setTable] = useState({ rows: [], total: 0 })
    const [loaded, setLoaded] = useState(false)
    const [fetching, setFetching] = useState(false)
    const [error, setError] = useState('')
    const [reload, setReload] = useState(0)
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
    const [pageSelected, setPageSelected] = useState([])
    const pageSelectedRef = useRef(pageSelected)
    pageSelectedRef.current = pageSelected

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

    const [dragging, setDragging] = useState(false)
    const dragDepthRef = useRef(0)

    useEffect(() => {
      const timer = setTimeout(() => {
        setKeyword(search.trim())
        setPage(1)
      }, 300)
      return () => clearTimeout(timer)
    }, [search])

    // Fetch flat 1-level categories list.
    useEffect(() => {
      if (!canList) return undefined
      const controller = new AbortController()
      lumi.getDataProvider().getList({
        resource: 'file-folders',
        pagination: false,
        filters: [{ field: 'parent_id', operator: 'eq', value: '0' }],
        signal: controller.signal,
      })
        .then((result) => {
          if (controller.signal.aborted) return
          if (!Array.isArray(result?.data)) throw new Error(tRef.current('system.folderDialog.loadFailed', 'Could not load categories'))
          setCategories(result.data)
          setRootCaps({
            can_create: result.raw?.extra?.can_create === true,
            can_upload: result.raw?.extra?.can_upload === true,
            can_move_in: result.raw?.extra?.can_move_in === true,
          })
          setCategoryError('')
        })
        .catch((failure) => {
          if (controller.signal.aborted) return
          setCategoryError(failure?.message || tRef.current('system.folderDialog.loadFailed', 'Could not load categories'))
        })
      return () => controller.abort()
    }, [lumi, canList, categoryReload])

    // Fetch files for the active category ('all', 0, or category ID).
    useEffect(() => {
      if (!canList) {
        setLoaded(true)
        return undefined
      }
      const controller = new AbortController()
      const filters = []
      if (category !== 'all') filters.push({ field: 'folder_id', operator: 'eq', value: String(category) })
      if (keyword) filters.push({ field: 'keyword', operator: 'eq', value: keyword })
      if (kind) filters.push({ field: 'kind', operator: 'eq', value: kind })
      setFetching(true)
      lumi.getDataProvider().getList({ resource: 'files', pagination: { page, pageSize }, filters, signal: controller.signal })
        .then((result) => {
          if (controller.signal.aborted || currentCategory.current !== category) return
          const rows = result.data ?? []
          const total = result.total ?? 0
          const lastPage = Math.max(1, Math.ceil(total / pageSize))
          if (page > lastPage) {
            setPage(lastPage)
            return
          }
          rows.forEach(remember)
          setTable({ rows, total })
          setError('')
          setUploadAllowed(result.raw?.extra?.can_upload === true)
          setActive(previous => previous ? rows.find(row => String(row.id) === String(previous.id)) ?? previous : previous)
          const keep = new Set(rows.map(row => String(row.id)))
          if (activeRef.current) keep.add(String(activeRef.current.id))
          store.prune(keep)
        })
        .catch((failure) => {
          if (controller.signal.aborted || currentCategory.current !== category) return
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
    }, [lumi, store, canList, page, pageSize, keyword, kind, category, reload])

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
          if (result.data.folder_id != null) selectCategory(Number(result.data.folder_id))
          activate(result.data)
        })
        .catch((failure) => {
          if (!controller.signal.aborted) toast.open({ tone: 'danger', message: failure?.message || tRef.current('system.fileBrowser.openFailed', 'Could not open the file') })
        })
      return () => controller.abort()
    }, [lumi, picker, initialFileId, canDownload])

    useLayoutEffect(() => {
      if (bodyRef.current) bodyRef.current.scrollTop = 0
    }, [picker, page, pageSize, keyword, kind, category])

    const rows = table.rows
    const refresh = () => setReload(value => value + 1)
    const refreshCategories = () => setCategoryReload(value => value + 1)
    const showUpload = allowUpload && canCreate && uploadAllowed === true
    const uploadFolderId = category === 'all' ? 0 : Number(category)

    const mainButton = index => bodyRef.current?.querySelector('[data-fb-main][data-fb-index="' + index + '"]')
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
    const canBatch = !picker && (canEdit || canDelete)
    const togglePageSelect = useCallback((file) => {
      if (!file || !isWritable(file)) return
      const id = String(file.id)
      remember(file)
      setPageSelected(previous => previous.includes(id) ? previous.filter(item => item !== id) : [...previous, id])
    }, [])
    const clearPageSelection = useCallback(() => setPageSelected([]), [])

    useEffect(() => {
      if (picker || !pageSelected.length) return undefined
      const onKey = (event) => {
        if (event.key !== 'Escape' || event.defaultPrevented || dialog || menu || preview || folderEdit) return
        event.preventDefault()
        clearPageSelection()
      }
      window.addEventListener('keydown', onKey)
      return () => window.removeEventListener('keydown', onKey)
    }, [picker, pageSelected.length, dialog, menu, preview, folderEdit, clearPageSelection])
    function actionsFor(file) {
      const list = []
      if (!picker) list.push({ key: 'details', label: t('system.fileBrowser.details', 'Details'), icon: 'information-circle' })
      if (canDownload && tools.previewKind(file)) list.push({ key: 'preview', label: t('system.file.preview', 'Preview'), icon: 'view' })
      if (canDownload) list.push({ key: 'download', label: t('system.file.download', 'Download'), icon: 'download' })
      if (canShow) list.push({ key: 'copy', label: t('system.fileBrowser.copyLink', 'Copy link'), icon: 'link-01' })
      if (!picker && canEdit && isWritable(file)) list.push({ key: 'move', label: t('system.fileBrowser.move', 'Move to category…'), icon: 'folder-01' })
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

    // --- File context menu ---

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
      setMenu(current => current && { ...current, placed: true, left: x - hostBox.left, top: y - hostBox.top })
    }, [menu])

    useEffect(() => {
      if (menu?.placed) menuRef.current?.querySelector('[role=menuitem]:not(:disabled)')?.focus({ preventScroll: true })
    }, [menu?.placed])

    const menuOpen = Boolean(menu)
    useEffect(() => {
      if (!menuOpen) return undefined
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
      restoreFocus(current.origin)
      setMenu(null)
      run(key, current.file, current.index)
    }

    // --- File Actions ---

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
        if (pageSelectedRef.current.includes(id)) setPageSelected(previous => previous.filter(item => item !== id))
        setActive(previous => previous && String(previous.id) === id ? null : previous)
        setOpened(previous => previous && String(previous.id) === id ? null : previous)
        setPreview(previous => previous && String(previous.id) === id ? null : previous)
        queueFocus(typeof index === 'number' ? index : 0)
        if (rows.length === 1 && page > 1) setPage(value => value - 1)
        else refresh()
      }
      catch (failure) {
        toast.open({ tone: 'danger', message: failure?.message || t('system.file.deleteFailed', 'Could not remove the file') })
      }
      finally {
        setBusy('')
      }
    }

    async function confirmBatchDelete() {
      if (busy || dialog?.kind !== 'batch-delete') return
      const files = dialog.files ?? []
      if (!files.length) { setDialog(null); return }
      setBusy('batch-delete')
      const deletedIds = []
      const failedIds = []
      try {
        for (const file of files) {
          const id = String(file.id)
          try {
            await lumi.getDataProvider().deleteOne({ resource: 'files', id: file.id })
            deletedIds.push(id)
            known.current.delete(id)
            store.release(id)
          }
          catch {
            failedIds.push(id)
          }
        }
        const deletedSet = new Set(deletedIds)
        setDialog(null)
        if (deletedIds.length && selectedRef.current.some(id => deletedSet.has(id))) {
          changeSelection(selectedRef.current.filter(id => !deletedSet.has(id)))
        }
        setPageSelected(previous => previous.filter(id => !deletedSet.has(id)))
        setActive(previous => previous && deletedSet.has(String(previous.id)) ? null : previous)
        setOpened(previous => previous && deletedSet.has(String(previous.id)) ? null : previous)
        setPreview(previous => previous && deletedSet.has(String(previous.id)) ? null : previous)
        if (deletedIds.length && !failedIds.length) {
          toast.open({ tone: 'success', message: t('system.fileBrowser.batchDeleted', '{count} files removed', { count: deletedIds.length }) })
        }
        else if (deletedIds.length && failedIds.length) {
          toast.open({ tone: 'warning', message: t('system.fileBrowser.batchDeletePartial', '{deleted} files removed, {failed} could not be removed', { deleted: deletedIds.length, failed: failedIds.length }) })
        }
        else {
          toast.open({ tone: 'danger', message: t('system.file.deleteFailed', 'Could not remove the file') })
        }
        if (deletedIds.length) {
          if (deletedIds.length >= rows.length && page > 1) setPage(value => value - 1)
          else refresh()
        }
      }
      finally {
        setBusy('')
      }
    }

    async function send(files) {
      const list = Array.from(files ?? [])
      if (!showUpload || !list.length || uploadRef.current) return
      const targetCategory = currentCategory.current
      const controller = new AbortController()
      uploadRef.current = controller
      setUploading(true)
      const ids = []
      try {
        for (const file of list) {
          const body = await core.sendFile(lumi, file, { url: 'files?folder_id=' + uploadFolderId, method: 'POST', fieldName: 'file', signal: controller.signal })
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
          else if (currentCategory.current === targetCategory && ids.length === 1 && known.current.has(ids[0])) activate(known.current.get(ids[0]))
          setPage(1)
          refresh()
        }
      }
    }

    // --- Items ---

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
      const isPageSelected = !picker && pageSelected.includes(id)
      const showSelectBox = canBatch && isWritable(file)
      const currentFile = active ?? opened
      const isActive = !picker && Boolean(currentFile) && String(currentFile.id) === id
      const showMore = actionsFor(file).length > 0
      const size = tools.bytes(file.size, locale)
      const tabIndex = index === cursor ? 0 : -1
      const extension = /\.([a-z0-9]{1,8})$/i.exec(file.name)?.[1]
      const format = picker ? file.type : (extension || file.type?.split('/')[1] || '').toUpperCase()
      const attachedText = t('system.fileBrowser.attached', 'Attached')
      const selectBox = showSelectBox
        ? h('button', {
            type: 'button',
            role: 'checkbox',
            'aria-checked': isPageSelected,
            'aria-label': t('system.fileBrowser.selectFile', 'Select {name}', { name: file.name }),
            className: 'aula-fb__select-btn',
            'data-fb-select': id,
            onClick: (event) => {
              event.stopPropagation()
              togglePageSelect(file)
            },
          }, isPageSelected ? h(ui.LumiIcon, { name: 'check' }) : null)
        : null
      return h('li', {
        key: id,
        className: 'aula-fb__item',
        'data-selected': (picker ? isSelected : isPageSelected) || undefined,
        'data-active': isActive || undefined,
        'data-disabled': isAttached || undefined,
        onContextMenu: (event) => {
          if (openMenu(file, index, { x: event.clientX, y: event.clientY }, mainButton(index))) {
            event.preventDefault()
            setCursor(index)
          }
        },
      },
      view === 'list' ? selectBox : null,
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
          format ? h('span', null, format) : null,
          view === 'grid' && size ? h('span', null, size) : null)),
      view === 'list' ? h('span', { className: 'aula-fb__col aula-fb__col--size' }, size) : null,
      view === 'list' ? h('span', { className: 'aula-fb__col aula-fb__col--date' }, formatDate(file.created_at)) : null),
      view === 'grid' ? selectBox : null,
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

    // --- Categories sidebar ---

    function selectCategory(next) {
      const normalized = next === 'all' ? 'all' : Number(next)
      if (normalized !== 'all' && (!Number.isSafeInteger(normalized) || normalized < 0)) return
      if (normalized === currentCategory.current) return
      currentCategory.current = normalized
      setCategory(normalized)
      setTable({ rows: [], total: 0 })
      setLoaded(false)
      setError('')
      setActive(null)
      setOpened(null)
      setPreview(null)
      setMenu(null)
      setPageSelected([])
      setPage(1)
      setCursor(0)
      if (narrow) closeSidebar(false)
    }

    useLayoutEffect(() => {
      const node = rootRef.current
      if (!node || typeof ResizeObserver === 'undefined') return undefined
      const breakpoint = picker ? 600 : 720
      const measure = () => setNarrow(node.clientWidth > 0 && node.clientWidth < breakpoint)
      measure()
      const observer = new ResizeObserver(measure)
      observer.observe(node)
      return () => observer.disconnect()
    }, [picker])
    useEffect(() => setSidebarOpen(null), [narrow])

    const sidebarShown = canList && (sidebarOpen ?? !narrow)
    const drawer = sidebarShown && narrow
    const focusSidebarToggle = () => sidebarToggleRef.current?.querySelector('button')?.focus({ preventScroll: true })
    function closeSidebar(restore) {
      setSidebarOpen(false)
      if (restore) requestAnimationFrame(focusSidebarToggle)
    }

    useEffect(() => {
      if (!drawer) return undefined
      sidebarRef.current?.querySelector('.aula-fb__cat-btn')?.focus({ preventScroll: true })
      const onKey = (event) => {
        if (event.key !== 'Escape' || event.defaultPrevented || !sidebarRef.current?.contains(event.target) || event.target.closest('[data-folder-rename]')) return
        event.preventDefault()
        event.stopPropagation()
        closeSidebar(true)
      }
      window.addEventListener('keydown', onKey, true)
      return () => window.removeEventListener('keydown', onKey, true)
    }, [drawer])

    const folderPermissions = { rename: canEdit, delete: canDelete }
    function restoreFolderFocus() {
      requestAnimationFrame(() => {
        const origin = folderOrigin.current
        if (origin?.isConnected) origin.focus({ preventScroll: true })
        else (sidebarRef.current?.querySelector('.aula-fb__cat[data-active] .aula-fb__cat-btn') ?? bodyRef.current)?.focus({ preventScroll: true })
      })
    }
    function startRenameCategory(cat, event) {
      if (saving || folderMutation.current || !folderActionKeys(cat, folderPermissions).includes('rename')) return
      event?.stopPropagation()
      folderOrigin.current = event?.currentTarget ?? document.activeElement
      setFolderError('')
      setFolderName(cat.name)
      setFolderEdit(cat)
    }
    function startDeleteCategory(cat, event) {
      if (saving || folderMutation.current || !folderActionKeys(cat, folderPermissions).includes('delete')) return
      event?.stopPropagation()
      folderOrigin.current = event?.currentTarget ?? document.activeElement
      setFolderError('')
      setDialog({ kind: 'delete-folder', folder: cat })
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

    async function mutateCategory(deleting = false) {
      const cat = deleting ? dialog?.folder : folderEdit
      if (!cat || folderMutation.current) return
      const operation = deleting ? 'delete' : 'rename'
      if (!folderActionKeys(cat, folderPermissions).includes(operation)) return
      const name = folderName.trim()
      if (!deleting && !name) {
        setFolderError(t('system.folderDialog.nameRequired', 'Enter a category name'))
        return
      }
      if (!deleting && name === cat.name) {
        cancelFolderEdit()
        return
      }
      const controller = new AbortController()
      folderMutation.current = controller
      setFolderBusy(true)
      setFolderError('')
      try {
        await lumi.getDataProvider().custom({
          url: 'file-folders/' + encodeURIComponent(cat.id),
          method: deleting ? 'DELETE' : 'PATCH',
          ...(deleting ? {} : { payload: { name } }),
          signal: controller.signal,
        })
        if (controller.signal.aborted) return
        if (deleting) {
          setCategories(previous => removeFolderItem(previous, cat.id))
          if (String(currentCategory.current) === String(cat.id)) {
            currentCategory.current = 'all'
            setCategory('all')
            setPage(1)
            setPageSelected([])
          }
          setDialog(null)
          refreshCategories()
          refresh()
          toast.open({ tone: 'success', message: t('system.folderActions.deleted', 'Category deleted') })
        }
        else {
          setCategories(previous => renameFolderItem(previous, cat.id, name))
          setFolderEdit(null)
          refreshCategories()
          toast.open({ tone: 'success', message: t('system.folderActions.renamed', 'Category renamed') })
        }
        restoreFolderFocus()
      }
      catch (failure) {
        if (!controller.signal.aborted) {
          setFolderError(failure?.errors?.find(item => item?.path === 'name')?.message || failure?.message || t('system.folderActions.failed', 'Could not update the category. Try again.'))
        }
      }
      finally {
        if (folderMutation.current === controller) folderMutation.current = null
        if (!controller.signal.aborted) setFolderBusy(false)
      }
    }

    function renderCategoryEditor(cat) {
      return h('form', {
        className: 'aula-fb__folder-editor',
        'data-folder-rename': cat.id,
        onSubmit: (event) => { event.preventDefault(); event.stopPropagation(); void mutateCategory(false) },
        onClick: event => event.stopPropagation(),
        onKeyDown: (event) => {
          event.stopPropagation()
          if (event.key === 'Escape') { event.preventDefault(); cancelFolderEdit() }
        },
      },
      h(ui.LumiInput, {
        value: folderName,
        onChange: value => { setFolderName(value); setFolderError('') },
        autoFocus: true,
        size: 'sm',
        disabled: folderBusy,
        invalid: Boolean(folderError),
        ariaLabel: t('system.folderDialog.name', 'Category name'),
      }),
      h('div', { className: 'aula-fb__folder-edit-buttons' },
        h(ui.LumiButton, { type: 'submit', label: t('system.action.save', 'Save'), appearance: 'ghost', size: 'sm', loading: folderBusy, disabled: saving || !folderName.trim() }),
        h(ui.LumiButton, { type: 'button', label: t('system.action.cancel', 'Cancel'), appearance: 'ghost', size: 'sm', disabled: folderBusy, onClick: cancelFolderEdit })),
      folderError ? h('span', { className: 'aula-fb__folder-error', role: 'alert' }, folderError) : null)
    }

    const sidebarPanel = canList
      ? h('aside', {
          ref: sidebarRef,
          id: sidebarId,
          className: 'aula-fb__sidebar',
          'data-fb-sidebar': '',
          hidden: !sidebarShown,
          role: drawer ? 'dialog' : undefined,
          'aria-modal': drawer ? 'true' : undefined,
          'aria-label': t('system.fileBrowser.categories', 'Categories'),
        },
        h('div', { className: 'aula-fb__sidebar-head' },
          h('span', { className: 'aula-fb__sidebar-title' }, t('system.fileBrowser.categories', 'Categories')),
          h('div', { className: 'aula-fb__sidebar-actions' },
            canCreate && rootCaps.can_create === true
              ? h(ui.LumiButton, {
                  label: t('system.fileBrowser.newCategory', 'New category'),
                  icon: 'plus',
                  appearance: 'ghost',
                  size: 'sm',
                  shape: 'square',
                  disabled: saving,
                  onClick: () => {
                    folderOrigin.current = document.activeElement
                    setDialog({ kind: 'create-folder' })
                  },
                })
              : null,
            drawer
              ? h(ui.LumiButton, {
                  label: t('system.fileBrowser.hideCategories', 'Hide categories'),
                  icon: 'close',
                  appearance: 'ghost',
                  size: 'sm',
                  shape: 'square',
                  onClick: () => closeSidebar(true),
                })
              : null)),
        h('div', { className: 'aula-fb__sidebar-body' },
          h('nav', { 'aria-label': t('system.fileBrowser.categories', 'Categories') },
            h('ul', { className: 'aula-fb__cat-list' },
              h('li', { className: 'aula-fb__cat', 'data-category-id': 'all', 'data-active': category === 'all' || undefined },
                h('button', {
                  type: 'button',
                  className: 'aula-fb__cat-btn',
                  'aria-current': category === 'all' ? 'true' : undefined,
                  onClick: () => selectCategory('all'),
                },
                h('span', { className: 'aula-fb__cat-icon', 'aria-hidden': true }, h(ui.LumiIcon, { name: 'folder-library' })),
                h('span', { className: 'aula-fb__cat-label' }, t('system.fileBrowser.allFiles', 'All files')))),
              h('li', { className: 'aula-fb__cat', 'data-category-id': '0', 'data-active': category === 0 || undefined },
                h('button', {
                  type: 'button',
                  className: 'aula-fb__cat-btn',
                  'aria-current': category === 0 ? 'true' : undefined,
                  onClick: () => selectCategory(0),
                },
                h('span', { className: 'aula-fb__cat-icon', 'aria-hidden': true }, h(ui.LumiIcon, { name: 'inbox' })),
                h('span', { className: 'aula-fb__cat-label' }, t('system.fileBrowser.uncategorized', 'Uncategorized')))),
              categories.length > 0 ? h('li', { className: 'aula-fb__cat-sep', role: 'separator', 'aria-hidden': true }) : null,
              categories.map((cat) => {
                const isSelected = category !== 'all' && Number(category) === Number(cat.id)
                const isEditing = folderEdit && String(folderEdit.id) === String(cat.id)
                const keys = folderActionKeys(cat, folderPermissions)
                return h('li', {
                  key: cat.id,
                  className: 'aula-fb__cat',
                  'data-category-id': cat.id,
                  'data-active': isSelected || undefined,
                },
                isEditing
                  ? renderCategoryEditor(cat)
                  : h(Fragment, null,
                      h('button', {
                        type: 'button',
                        className: 'aula-fb__cat-btn',
                        title: cat.name,
                        'aria-current': isSelected ? 'true' : undefined,
                        onClick: () => selectCategory(Number(cat.id)),
                      },
                      h('span', { className: 'aula-fb__cat-icon', 'aria-hidden': true }, h(ui.LumiIcon, { name: isSelected ? 'folder-open' : 'folder-01' })),
                      h('span', { className: 'aula-fb__cat-label' }, cat.name)),
                      keys.length > 0
                        ? h('span', { className: 'aula-fb__cat-actions' },
                            keys.includes('rename')
                              ? h(ui.LumiButton, {
                                  'data-category-action': 'rename',
                                  label: t('system.file.rename', 'Rename'),
                                  icon: 'edit',
                                  appearance: 'ghost',
                                  size: 'sm',
                                  shape: 'square',
                                  disabled: saving || folderBusy,
                                  onClick: event => startRenameCategory(cat, event),
                                })
                              : null,
                            keys.includes('delete')
                              ? h(ui.LumiButton, {
                                  'data-category-action': 'delete',
                                  label: t('system.action.delete', 'Delete'),
                                  icon: 'delete-02',
                                  appearance: 'ghost',
                                  size: 'sm',
                                  shape: 'square',
                                  disabled: saving || folderBusy,
                                  onClick: event => startDeleteCategory(cat, event),
                                })
                              : null)
                        : null))
              }))),
          categoryError
            ? h('div', { className: 'aula-fb__sidebar-error', role: 'alert' },
                h('span', null, categoryError),
                h(ui.LumiButton, { label: t('system.file.retry', 'Try again'), appearance: 'outline', size: 'sm', onClick: refreshCategories }))
            : null,
          !picker
            ? h(Fragment, null,
                h('div', { className: 'aula-fb__cat-sep', role: 'separator', 'aria-hidden': true }),
                h('div', { className: 'aula-fb__sidebar-section' }, t('system.fileBrowser.kind', 'File type')),
                h('nav', { 'aria-label': t('system.fileBrowser.kind', 'File type') },
                  h('ul', { className: 'aula-fb__cat-list' },
                    [
                      { value: '', icon: 'layers-01', label: kindLabel[''] },
                      { value: 'image', icon: 'image-01', label: kindLabel.image },
                      { value: 'document', icon: 'file-02', label: kindLabel.document },
                      { value: 'video', icon: 'video-01', label: kindLabel.video },
                      { value: 'audio', icon: 'play', label: kindLabel.audio },
                      { value: 'other', icon: 'archive', label: kindLabel.other },
                    ].map(item => h('li', {
                      key: item.value || 'all',
                      className: 'aula-fb__cat',
                      'data-kind': item.value || 'all',
                      'data-active': kind === item.value || undefined,
                    },
                    h('button', {
                      type: 'button',
                      className: 'aula-fb__cat-btn',
                      'aria-current': kind === item.value ? 'true' : undefined,
                      onClick: () => {
                        setKind(item.value)
                        setPage(1)
                        if (narrow) closeSidebar(false)
                      },
                    },
                    h('span', { className: 'aula-fb__cat-icon', 'aria-hidden': true }, h(ui.LumiIcon, { name: item.icon })),
                    h('span', { className: 'aula-fb__cat-label' }, item.label)))))))
            : null))
      : null

    const sidebarToggle = canList && narrow
      ? h('span', { ref: sidebarToggleRef, className: 'aula-fb__sidebar-toggle', 'data-open': sidebarShown || undefined },
          h(ui.LumiButton, {
            label: sidebarShown ? t('system.fileBrowser.hideCategories', 'Hide categories') : t('system.fileBrowser.showCategories', 'Show categories'),
            icon: 'folder-library',
            appearance: 'ghost',
            size: 'sm',
            shape: 'square',
            'aria-expanded': sidebarShown,
            'aria-controls': sidebarId,
            onClick: () => {
              if (sidebarShown && sidebarRef.current?.contains(document.activeElement)) focusSidebarToggle()
              setSidebarOpen(!sidebarShown)
            },
          }))
      : null

    // --- Regions ---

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

    const searchPrefix = h('span', { className: 'aula-fb__search-icon', 'aria-hidden': true }, h(ui.LumiIcon, { name: 'search' }))

    const searchInput = h('div', { className: 'aula-fb__search' },
      h(ui.LumiInput, {
        type: 'search',
        value: search,
        clearable: true,
        prefix: searchPrefix,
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

    const pageTitle = t('system.fileBrowser.title', 'File library')
    const activeCategoryLabel = category === 'all'
      ? t('system.fileBrowser.allFiles', 'All files')
      : category === 0
        ? t('system.fileBrowser.uncategorized', 'Uncategorized')
        : (categories.find(item => Number(item.id) === Number(category))?.name ?? t('system.fileBrowser.allFiles', 'All files'))
    const fileCount = picker && loaded && canList ? h('span', { className: 'aula-fb__count', 'aria-live': 'polite' }, t('system.fileBrowser.total', '{count} files', { count: table.total })) : null
    const viewOptions = [
      { value: 'grid', icon: 'grid-view', label: t('system.fileBrowser.viewGrid', 'Grid') },
      { value: 'list', icon: 'list-view', label: t('system.fileBrowser.viewList', 'List') },
    ]
    const viewSwitch = h('div', {
      className: 'aula-fb__view-switch',
      role: 'group',
      'aria-label': t('system.fileBrowser.view', 'View'),
    }, viewOptions.map((item) => {
      const btn = h('button', {
        key: item.value,
        type: 'button',
        className: 'aula-fb__view-btn',
        'aria-pressed': view === item.value,
        'aria-label': item.label,
        onClick: () => setView(item.value),
      }, h(ui.LumiIcon, { name: item.icon }))
      return ui.LumiTooltip ? h(ui.LumiTooltip, { key: item.value, content: item.label, side: 'bottom' }, btn) : btn
    }))

    const subbar = picker
      ? h('div', { className: 'aula-fb__sub' },
          sidebarToggle,
          fileCount ?? h('span', { className: 'aula-fb__count' }),
          viewSwitch)
      : h('div', { className: 'aula-fb__page-tools' },
          h('div', { className: 'aula-fb__page-tools-start' },
            sidebarToggle,
            h('span', { className: 'aula-fb__page-heading' }, activeCategoryLabel),
            loaded && canList
              ? h('span', { className: 'aula-fb__page-count', 'aria-live': 'polite' }, t('system.fileBrowser.itemCount', '{count} items', { count: table.total }))
              : null,
            kind
              ? h('button', {
                  type: 'button',
                  className: 'aula-fb__page-kind-pill',
                  onClick: () => { setKind(''); setPage(1) },
                },
                h('span', null, kindLabel[kind]),
                h(ui.LumiIcon, { name: 'close' }))
              : null),
          h('div', { className: 'aula-fb__page-views' },
            h('div', { className: 'aula-fb__page-search' },
              h(ui.LumiInput, {
                type: 'search',
                value: search,
                clearable: true,
                prefix: searchPrefix,
                placeholder: t('system.file.search', 'Search by name'),
                ariaLabel: t('system.file.search', 'Search by name'),
                onChange: setSearch,
              })),
            viewSwitch))

    function content() {
      if (!canList) {
        return h('div', { className: 'aula-fb__state' }, h(admin.LumiEmptyState, {
          kind: 'permission',
          surface: 'plain',
          compact: true,
          title: t('system.fileBrowser.noAccess', 'You cannot view the file library'),
          reason: t('system.fileBrowser.noAccessReason', 'Viewing files needs the file list permission'),
          nextStep: t('system.fileBrowser.noAccessNext', 'Ask an administrator for access'),
        }))
      }
      if (!loaded) {
        if (!picker) {
          return h('div', { className: 'aula-fb__items aula-fb__items--grid', role: 'status', 'aria-label': t('system.file.loading', 'Loading files') },
            Array.from({ length: 8 }, (_, idx) => h('div', { key: idx, className: 'aula-fb__skel-card' },
              h('div', { className: 'aula-fb__skel-thumb', 'data-skeleton': 'shimmer' }),
              h('div', { className: 'aula-fb__skel-body' },
                h('div', { className: 'aula-fb__skel-line', 'data-skeleton': 'shimmer' }),
                h('div', { className: 'aula-fb__skel-line aula-fb__skel-line--short', 'data-skeleton': 'shimmer' })))))
        }
        return h('div', { className: 'aula-fb__state', role: 'status' }, h(ui.LumiSpinner, { label: t('system.file.loading', 'Loading files') }))
      }
      if (error && !rows.length) {
        return h('div', { className: 'aula-fb__state' }, h(admin.LumiEmptyState, {
          kind: 'error',
          surface: 'plain',
          compact: true,
          title: t('system.file.loadFailed', 'Could not load files'),
          reason: error,
          nextStep: t('system.file.retryHint', 'Check the connection, then try again'),
          actionLabel: t('system.file.retry', 'Try again'),
          onAction: refresh,
        }))
      }
      if (!rows.length) {
        return h('div', { className: 'aula-fb__state' }, h(admin.LumiEmptyState, keyword || kind
          ? { kind: 'empty', surface: 'plain', compact: true, title: t('system.file.noMatch', 'No files match'), reason: t('system.fileBrowser.noMatchHint', 'Try another name or file type'), actionLabel: t('system.fileBrowser.clearFilters', 'Clear filters'), onAction: clearFilters }
          : { kind: 'empty', surface: 'plain', compact: true, title: t('system.file.empty', 'No files yet'), reason: showUpload ? t('system.file.emptyHint', 'Upload a file to start') : '' }))
      }
      return h('ul', { className: 'aula-fb__items aula-fb__items--' + view, 'aria-label': t('system.files', 'Files') },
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
      const size = tools.bytes(file.size, locale)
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
          format || size || created
            ? h('p', { className: 'aula-fb__detail-meta' },
                format ? h('span', { title: file.type || undefined }, format) : null,
                size ? h('span', null, size) : null,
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
        return h(FolderDialog, {
          action: dialog,
          folderId: uploadFolderId,
          onClose: () => setDialog(null),
          onComplete: () => {
            if (dialog.kind === 'move') {
              setOpened(null)
              setActive(null)
              if (dialog.files) clearPageSelection()
              setDialog(null)
              refresh()
            }
            else {
              setDialog(null)
              refreshCategories()
              restoreFolderFocus()
            }
          },
        })
      }
      if (dialog.kind === 'batch-delete') {
        return h(ui.LumiDialog, {
          open: true,
          size: 'sm',
          tone: 'danger',
          title: t('system.fileBrowser.batchDeleteTitle', 'Remove selected files?'),
          description: t('system.fileBrowser.batchDeleteNotice', 'Remove {count} selected files? Files still used elsewhere cannot be removed.', { count: dialog.files.length }),
          confirmText: t('system.action.delete', 'Delete'),
          cancelText: t('system.action.cancel', 'Cancel'),
          loading: busy === 'batch-delete',
          onConfirm: confirmBatchDelete,
          onCancel: () => setDialog(null),
        })
      }
      if (dialog.kind === 'delete-folder') {
        return h(ui.LumiDialog, {
          open: true,
          size: 'sm',
          tone: 'danger',
          title: t('system.folderActions.deleteTitle', 'Delete category?'),
          description: t('system.folderActions.deleteNotice', 'Delete category “{name}”? Files in this category will move to Uncategorized and will not be removed.', { name: dialog.folder.name }),
          confirmText: t('system.action.delete', 'Delete'),
          cancelText: t('system.action.cancel', 'Cancel'),
          loading: folderBusy,
          onConfirm: () => mutateCategory(true),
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
          page,
          pageSize,
          total: table.total,
          variant: picker ? 'simple' : undefined,
          pageSizeOptions: picker ? undefined : PAGE_SIZE_OPTIONS,
          showTotal: picker ? undefined : true,
          disabled: fetching,
          ariaLabel: t('system.file.pages', 'Pages of files'),
          onPageChange: turnPage,
          onPageSizeChange: picker ? undefined : (next) => {
            setLibraryPageSize(next)
            setPage(1)
            setCursor(0)
          },
        })
      : null

    const pickerFooter = picker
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
      : null

    const pageFooter = !picker && pager ? h('footer', { className: 'aula-fb__foot' }, pager) : null
    const alertBar = error && rows.length ? h('div', { className: 'aula-fb__alert' }, h(ui.LumiAlert, { tone: 'danger', message: error })) : null
    const body = h('div', {
      ref: bodyRef,
      className: 'aula-fb__body',
      tabIndex: -1,
      'aria-busy': fetching ? 'true' : undefined,
      onKeyDown: bodyKeyDown,
    }, content())

    function batchBar() {
      if (picker || !pageSelected.length) return null
      const selectedFiles = pageSelected.map(id => rows.find(row => String(row.id) === id) ?? known.current.get(id)).filter(Boolean)
      const writableSelected = selectedFiles.filter(isWritable)
      const selectablePageIds = rows.filter(isWritable).map(row => String(row.id))
      const allPageSelected = selectablePageIds.length > 0 && selectablePageIds.every(id => pageSelected.includes(id))
      const actions = []
      if (selectablePageIds.length > 0 && !allPageSelected) {
        actions.push({ value: 'select-all', label: t('system.fileBrowser.selectAllPage', 'Select all'), icon: 'check' })
      }
      if (canEdit && writableSelected.length > 0) {
        actions.push({ value: 'move', label: t('system.fileBrowser.batchMove', 'Move to category'), icon: 'folder-01' })
      }
      if (canDelete && writableSelected.length > 0) {
        actions.push({ value: 'delete', label: t('system.fileBrowser.batchDelete', 'Delete'), icon: 'delete-02', tone: 'danger' })
      }
      return h('div', { className: 'aula-fb__batch-bar', 'data-fb-batch': '' },
        h('div', { className: 'aula-fb__batch-card' },
          h(ui.LumiSelectionBar, {
            count: pageSelected.length,
            actions,
            disabled: Boolean(busy),
            onClear: clearPageSelection,
            onAction: (action) => {
              if (action === 'select-all') {
                rows.filter(isWritable).forEach(remember)
                setPageSelected(idsOf([...pageSelectedRef.current, ...selectablePageIds]))
              }
              else if (action === 'move') setDialog({ kind: 'move', files: writableSelected })
              else if (action === 'delete') setDialog({ kind: 'batch-delete', files: writableSelected })
            },
          })))
    }

    const browser = h('section', {
      ref: rootRef,
      className: ['aula-fb', 'aula-fb--' + (picker ? 'picker' : 'page'), !picker && active ? 'aula-fb--detail' : '', !picker && pageSelected.length ? 'aula-fb--selecting' : ''].filter(Boolean).join(' '),
      'data-fb-narrow': narrow ? '' : undefined,
      'aria-label': picker ? t('system.fileBrowser.pickerLabel', 'Choose files') : t('system.files', 'Files'),
    },
    h('style', { href: 'aula-file-browser', precedence: 'default' }, STYLE),
    pickerHeader,
    h('div', { className: 'aula-fb__main' },
      sidebarPanel,
      drawer ? h('div', { className: 'aula-fb__scrim', 'aria-hidden': true, onClick: () => closeSidebar(true) }) : null,
      h('div', {
        className: 'aula-fb__pane',
        inert: drawer || undefined,
        onDragEnter: !picker && showUpload
          ? (event) => {
              if (!event.dataTransfer?.types?.includes('Files')) return
              event.preventDefault()
              dragDepthRef.current += 1
              setDragging(true)
            }
          : undefined,
        onDragOver: !picker && showUpload
          ? (event) => {
              if (!event.dataTransfer?.types?.includes('Files')) return
              event.preventDefault()
              event.dataTransfer.dropEffect = 'copy'
            }
          : undefined,
        onDragLeave: !picker && showUpload
          ? () => {
              dragDepthRef.current = Math.max(0, dragDepthRef.current - 1)
              if (dragDepthRef.current === 0) setDragging(false)
            }
          : undefined,
        onDrop: !picker && showUpload
          ? (event) => {
              event.preventDefault()
              dragDepthRef.current = 0
              setDragging(false)
              if (event.dataTransfer?.files?.length && !uploadRef.current) send(event.dataTransfer.files)
            }
          : undefined,
      },
        subbar,
        alertBar,
        body,
        dragging && showUpload && !picker
          ? h('div', { className: 'aula-fb__dropzone', 'aria-hidden': true },
              h(ui.LumiIcon, { name: 'upload' }),
              h('span', null, t('system.fileBrowser.dropRelease', 'Drop to upload to current category')))
          : null,
        batchBar(),
        pageFooter,
        detailPanel())),
    pickerFooter,
    menuPanel(),
    dialogs(),
    preview
      ? h(FilePreview, {
          file: preview,
          sourceKey: downloadPath(preview),
          load: options => tools.fetchMediaBlob(lumi, downloadPath(preview), options),
          description: [preview.type, tools.bytes(preview.size, locale)].filter(Boolean).join('  '),
          onDownload: canDownload ? item => item.url ? tools.saveUrl(item.url, preview.name) : download(preview) : undefined,
          onUnavailable: () => { setPreview(null); tools.notifyUnavailable(toast, t, preview) },
          onClose: () => setPreview(null),
        })
      : null)

    const pageHeader = h(admin.LumiPageHeader, {
      title: pageTitle,
      description: t('system.fileBrowser.description', 'Manage images, documents and media assets'),
      actions: uploadButton,
    })
    return picker ? browser : h(Fragment, null, pageHeader, browser)
  }
}
