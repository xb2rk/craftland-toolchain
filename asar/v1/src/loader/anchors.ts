export interface LoaderAnchor {
  /** Spec path selector: literal leaf path or `name:<prefix>`. */
  path: string;
  /** Exact head anchor in the stock leaf (must occur exactly once). */
  find: string;
  /** Snippet file path relative to the built runtime root. */
  snippetFile: string;
  label: string;
}

/**
 * Bootstrap injection points: main-process head (M1) and the three
 * renderer entry heads (R1). Anchors are re-verified against every new
 * stock with `loader verify-anchors` before building.
 */
export const DEFAULT_ANCHORS: readonly LoaderAnchor[] = [
  {
    path: "background.js",
    find: "(()=>{var __webpack_modules__={199:(e,t,n)=>{",
    snippetFile: "snippets/main-loader.js",
    label: "M1 main-process head",
  },
  {
    path: "name:editorview",
    find: "(()=>{var e={106:(e,t,a)=>{",
    snippetFile: "snippets/renderer-loader.js",
    label: "R1 editorview entry head",
  },
  {
    path: "name:gameview",
    find: "(()=>{var e={363:(e,t,i)=>{",
    snippetFile: "snippets/renderer-loader.js",
    label: "R1 gameview entry head",
  },
  {
    path: "name:index",
    find: "(()=>{var e={196:(e,t,a)=>{",
    snippetFile: "snippets/renderer-loader.js",
    label: "R1 index entry head",
  },
];

/** Design-doc anchors not used by the loader spec (INFO only, never fatal). */
export const INFO_CATALOG: ReadonlyArray<readonly [string, string]> = [
  ["M2-open", "createScheme(e,t=__dirname){d.protocol.handle(e,(async n=>{"],
  ["M2-close", "u}})}))}initModule(){"],
  ["M-fallback", "d.app.whenReady().then((()=>{"],
  ["R1-game", "(()=>{var e={363:(e,t,i)=>{"],
  ["R1-index", "(()=>{var e={196:(e,t,a)=>{"],
  ["R-tail-editor", "//# sourceMappingURL=editorview.fb057455.js.map"],
  [
    "warn-off original find",
    'console.warn("Send UpdateResourceByData to Unity",e.name,e.uuid,e.type,e.data?.substring(0,64))',
  ],
];
