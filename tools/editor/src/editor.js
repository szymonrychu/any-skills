// The rich markdown editor of the skill page: CodeMirror 6, mounted by
// static/edit.js in a shadow root in place of a card's text area. It never
// changes bytes the user did not edit: lines split on LF only, so a CR stays a
// (hidden) character of the text, and getValue returns the text exactly.
import { EditorSelection, EditorState } from "@codemirror/state";
import { EditorView, ViewPlugin, Decoration, WidgetType, keymap, drawSelection, showPanel } from "@codemirror/view";
import { defaultKeymap, history, historyKeymap } from "@codemirror/commands";
import { markdown, markdownLanguage } from "@codemirror/lang-markdown";
import { syntaxTree } from "@codemirror/language";
import { autocompletion, completionKeymap, startCompletion } from "@codemirror/autocomplete";

// Where a reference is never one (C6): code, raw HTML and autolinks.
const NO_REF = new Set(["InlineCode", "CodeText", "FencedCode", "CodeBlock", "CodeInfo", "CodeMark",
  "HTMLBlock", "HTMLTag", "CommentBlock", "Comment", "ProcessingInstructionBlock", "Autolink", "URL"]);
// A reference in editing form, the name by the name rule of C5.
const CHIP_RE = /\[\[skill:([a-z0-9]+(?:-[a-z0-9]+)*)\]\]/g;
const NAME_MAX = 64;
const ESCAPE_WINDOW = 64; // backslashes looked at before a [[
const SUGGEST_DEBOUNCE_MS = 150;

function noRef(state, pos) {
  for (let n = syntaxTree(state).resolveInner(pos, 1); n; n = n.parent) if (NO_REF.has(n.name)) return true;
  return false;
}

// escaped is true when the character at pos is preceded by an odd number of backslashes.
function escaped(text, pos) {
  let n = 0;
  while (pos - n - 1 >= 0 && text[pos - n - 1] === "\\") n++;
  return n % 2 === 1;
}

class Chip extends WidgetType {
  constructor(name) { super(); this.name = name; }
  eq(o) { return o.name === this.name; }
  toDOM() {
    const s = document.createElement("span");
    s.className = "cm-chip";
    s.textContent = this.name;
    s.title = "Reference to the skill " + this.name;
    return s;
  }
  ignoreEvent() { return false; }
}
const hide = Decoration.replace({});

function activeLines(state) {
  const set = new Set();
  for (const r of state.selection.ranges) {
    const a = state.doc.lineAt(r.from).number, b = state.doc.lineAt(r.to).number;
    for (let i = a; i <= b; i++) set.add(i);
  }
  return set;
}

// build gives the decorations of the visible text: the rich look, markers
// hidden off the cursor lines, reference chips and the CR at a line end hidden.
// Chips and hidden CRs are atomic: the cursor skips them and Backspace removes
// them whole.
function build(view) {
  const { state } = view;
  const act = activeLines(state);
  const out = [], atomic = [];
  const line = (p) => state.doc.lineAt(p).number;
  const off = (p) => !act.has(line(p));
  const lines = (a, b, cls) => { for (let l = a; l <= b; l++) out.push(Decoration.line({ class: cls(l) }).range(state.doc.line(l).from)); };
  for (const { from, to } of view.visibleRanges) {
    syntaxTree(state).iterate({
      from, to,
      enter(n) {
        const nm = n.name;
        let m;
        if ((m = /^ATXHeading([1-6])$/.exec(nm))) {
          out.push(Decoration.line({ class: "cm-h cm-h" + m[1] }).range(state.doc.lineAt(n.from).from));
        } else if ((m = /^SetextHeading([12])$/.exec(nm))) {
          lines(line(n.from), line(n.to), () => "cm-h cm-h" + m[1]);
        } else if (nm === "HeaderMark" && n.node.parent.name.startsWith("ATX") && off(n.from)) {
          const e = n.to + (state.doc.sliceString(n.to, n.to + 1) === " " ? 1 : 0);
          out.push(hide.range(n.from, e));
        } else if (nm === "StrongEmphasis") out.push(Decoration.mark({ class: "cm-strong" }).range(n.from, n.to));
        else if (nm === "Emphasis") out.push(Decoration.mark({ class: "cm-em" }).range(n.from, n.to));
        else if (nm === "Strikethrough") out.push(Decoration.mark({ class: "cm-strike" }).range(n.from, n.to));
        else if (nm === "InlineCode") out.push(Decoration.mark({ class: "cm-icode" }).range(n.from, n.to));
        else if (nm === "Link") out.push(Decoration.mark({ class: "cm-link" }).range(n.from, n.to));
        else if ((nm === "EmphasisMark" || nm === "StrikethroughMark" || (nm === "CodeMark" && n.node.parent.name === "InlineCode")) && off(n.from)) {
          out.push(hide.range(n.from, n.to));
        } else if (nm === "FencedCode" || nm === "CodeBlock") {
          const a = line(n.from), b = line(n.to);
          lines(a, b, (l) => "cm-codeblock" + (nm === "FencedCode" && (l === a || l === b) ? " cm-fence" : ""));
        } else if (nm === "ListMark") out.push(Decoration.mark({ class: "cm-listmark" }).range(n.from, n.to));
        else if (nm === "QuoteMark") out.push(Decoration.mark({ class: "cm-quotemark" }).range(n.from, n.to));
        else if (nm === "Blockquote") lines(line(n.from), line(n.to), () => "cm-quote");
        else if (nm === "TableHeader") out.push(Decoration.line({ class: "cm-th" }).range(state.doc.lineAt(n.from).from));
      },
    });
    for (let l = line(from); l <= line(to); l++) {
      const ln = state.doc.line(l);
      CHIP_RE.lastIndex = 0;
      let m;
      while ((m = CHIP_RE.exec(ln.text))) {
        const s = ln.from + m.index;
        if (m[1].length > NAME_MAX || escaped(ln.text, m.index) || noRef(state, s)) continue;
        const d = Decoration.replace({ widget: new Chip(m[1]) }).range(s, s + m[0].length);
        out.push(d); atomic.push(d);
      }
      if (ln.text.endsWith("\r")) { const d = hide.range(ln.to - 1, ln.to); out.push(d); atomic.push(d); }
    }
  }
  return { deco: Decoration.set(out, true), atomic: Decoration.set(atomic, true) };
}

const live = ViewPlugin.fromClass(class {
  constructor(view) { ({ deco: this.deco, atomic: this.atomic } = build(view)); }
  update(u) {
    if (u.docChanged || u.selectionSet || u.viewportChanged || syntaxTree(u.startState) !== syntaxTree(u.state))
      ({ deco: this.deco, atomic: this.atomic } = build(u.view));
  }
}, {
  decorations: (v) => v.deco,
  provide: (p) => EditorView.atomicRanges.of((view) => view.plugin(p)?.atomic ?? Decoration.none),
});

// skillSource completes [[ and [[skill: with the skills of /skills/suggest and
// [[tool: with its tools; a pick inserts [[skill:name]] or [[tool:server/name]].
// Never in code, HTML or after a backslash.
function skillSource(suggestURL) {
  return async (ctx) => {
    const m = ctx.matchBefore(/\[\[(?:tool:[A-Za-z0-9._\/-]*|(?:skill:)?[a-z0-9-]*)/);
    if (!m) return null;
    // only a bounded window before the match decides an escape: never the whole text
    const lead = ctx.state.doc.sliceString(Math.max(0, m.from - ESCAPE_WINDOW), m.from);
    if (escaped(lead, lead.length) || noRef(ctx.state, m.from)) return null;
    const tool = m.text.startsWith("[[tool:");
    const q = tool ? m.text.slice(2) : m.text.replace(/^\[\[(skill:)?/, "");
    // one request per pause in typing: a keystroke aborts the context and the wait
    await new Promise((r) => setTimeout(r, SUGGEST_DEBOUNCE_MS));
    if (ctx.aborted) return null;
    const ac = new AbortController();
    ctx.addEventListener("abort", () => ac.abort());
    let items;
    try {
      const r = await fetch(suggestURL + "?q=" + encodeURIComponent(q), { signal: ac.signal, headers: { Accept: "application/json" }, credentials: "same-origin" });
      if (!r.ok) return null;
      items = await r.json();
    } catch { return null; }
    if (!Array.isArray(items)) return null;
    return {
      from: m.from, filter: false,
      options: items.map((s) => ({ label: String(s.name), detail: String(s.description || ""), type: "text", apply: (tool ? "[[tool:" : "[[skill:") + s.name + "]]" })),
    };
  };
}

// Toolbar commands. wrap puts a marker around every selection (or an empty
// pair at the cursor) and keeps the inner text selected.
const wrap = (mark) => (view) => {
  view.dispatch(view.state.changeByRange((r) => ({
    changes: [{ from: r.from, insert: mark }, { from: r.to, insert: mark }],
    range: EditorSelection.range(r.from + mark.length, r.to + mark.length),
  })), { scrollIntoView: true, userEvent: "input" });
  return true;
};
const list = (view) => {
  const { state } = view;
  const seen = new Set(), changes = [];
  for (const r of state.selection.ranges) {
    for (let l = state.doc.lineAt(r.from).number; l <= state.doc.lineAt(r.to).number; l++) {
      if (seen.has(l)) continue;
      seen.add(l);
      changes.push({ from: state.doc.line(l).from, insert: "- " });
    }
  }
  view.dispatch({ changes, userEvent: "input" });
  return true;
};
const link = (view) => {
  view.dispatch(view.state.changeByRange((r) => {
    const text = view.state.sliceDoc(r.from, r.to) || "text";
    const ins = "[" + text + "](url)";
    const u = r.from + text.length + 3;
    return { changes: { from: r.from, to: r.to, insert: ins }, range: EditorSelection.range(u, u + 3) };
  }), { scrollIntoView: true, userEvent: "input" });
  return true;
};
const reference = (view) => {
  view.dispatch(view.state.replaceSelection("[["), { userEvent: "input" });
  startCompletion(view);
  return true;
};

const TOOLS = [
  ["Bold", "B", wrap("**"), "Mod-b"],
  ["Italic", "I", wrap("*"), "Mod-i"],
  ["Code", "Code", wrap("`"), "Mod-e"],
  ["List", "List", list, null],
  ["Link", "Link", link, "Mod-k"],
  ["Reference to a skill", "Skill", reference, null],
];

function toolbar(view) {
  const dom = document.createElement("div");
  dom.className = "cm-toolbar";
  dom.setAttribute("role", "toolbar");
  dom.setAttribute("aria-label", "Formatting");
  for (const [label, text, run, key] of TOOLS) {
    const b = document.createElement("button");
    b.type = "button";
    b.className = "cm-tool";
    b.textContent = text;
    b.setAttribute("aria-label", label);
    b.title = label + (key ? " (" + key.replace("Mod", "Ctrl") + ")" : "");
    b.dataset.tool = text.toLowerCase();
    b.addEventListener("mousedown", (e) => e.preventDefault());
    b.addEventListener("click", () => { run(view); view.focus(); });
    dom.append(b);
  }
  return { dom, top: true };
}

const v = (n, fb) => "var(" + n + ", " + fb + ")";
const radius = v("--md-sys-shape-corner-small", "0.5rem");
const bodyMedium = v("--md-sys-typescale-body-medium-font-size", "0.875rem");
const bodySmall = v("--md-sys-typescale-body-small-font-size", "0.75rem");
const space1 = v("--app-space-1", "0.25rem");
const space3 = v("--app-space-3", "0.5rem");
const theme = EditorView.theme({
  "&": { color: v("--ink", "CanvasText"), backgroundColor: v("--surface", "Canvas"), border: "1px solid " + v("--line-2", "GrayText"), borderRadius: radius, minHeight: "10em" },
  "&.cm-focused": { outline: "2px solid " + v("--accent", "Highlight"), outlineOffset: "1px" },
  ".cm-scroller": { fontFamily: v("--app-font-sans", "system-ui, sans-serif"), fontSize: bodyMedium, lineHeight: "1.5", maxHeight: "70vh", overflow: "auto" },
  ".cm-content": { padding: space3, caretColor: v("--ink", "CanvasText"), whiteSpace: "pre-wrap", minHeight: "8em" },
  ".cm-cursor, .cm-dropCursor": { borderLeftColor: v("--ink", "CanvasText") },
  ".cm-selectionBackground, &.cm-focused > .cm-scroller > .cm-selectionLayer .cm-selectionBackground": { background: v("--accent-soft", "Highlight") },
  ".cm-panels": { backgroundColor: v("--sunk", "Canvas"), color: v("--ink", "CanvasText"), borderRadius: radius + " " + radius + " 0 0" },
  ".cm-panels-top": { borderBottom: "1px solid " + v("--line", "GrayText") },
  ".cm-toolbar": { display: "flex", flexWrap: "wrap", gap: space1, padding: space1 },
  ".cm-tool": { font: "inherit", fontSize: bodySmall, color: v("--ink", "ButtonText"), background: v("--surface", "ButtonFace"), border: "1px solid " + v("--line-2", "GrayText"), borderRadius: radius, padding: space1 + " " + space3, cursor: "pointer" },
  ".cm-tool:hover": { background: v("--accent-soft", "Highlight") },
  ".cm-tool:focus-visible": { outline: "2px solid " + v("--accent", "Highlight") },
  ".cm-tool[data-tool=b]": { fontWeight: "700" },
  ".cm-tool[data-tool=i]": { fontStyle: "italic" },
  ".cm-h": { fontWeight: "700" },
  ".cm-h1": { fontSize: "1.5em" }, ".cm-h2": { fontSize: "1.3em" }, ".cm-h3": { fontSize: "1.15em" },
  ".cm-strong": { fontWeight: "700" }, ".cm-em": { fontStyle: "italic" }, ".cm-strike": { textDecoration: "line-through" },
  ".cm-link": { color: v("--accent", "LinkText") },
  ".cm-icode": { fontFamily: v("--mono", "monospace"), fontSize: bodySmall, background: v("--sunk", "Canvas"), borderRadius: v("--md-sys-shape-corner-extra-small", "0.25rem") },
  ".cm-codeblock": { fontFamily: v("--mono", "monospace"), fontSize: bodySmall, background: v("--sunk", "Canvas") },
  ".cm-fence": { color: v("--muted", "GrayText") },
  ".cm-listmark, .cm-quotemark": { color: v("--accent", "LinkText"), fontWeight: "700" },
  ".cm-quote": { borderLeft: "3px solid " + v("--line-2", "GrayText"), paddingLeft: "6px !important" },
  ".cm-th": { fontWeight: "700" },
  ".cm-chip": { background: v("--accent-soft", "Highlight"), color: v("--accent", "LinkText"), border: "1px solid " + v("--accent-line", "LinkText"), borderRadius: "10px", padding: "0 8px", fontSize: "0.9em" },
  ".cm-tooltip": { background: v("--surface", "Canvas"), color: v("--ink", "CanvasText"), border: "1px solid " + v("--line-2", "GrayText") },
  ".cm-tooltip-autocomplete ul li[aria-selected]": { background: v("--accent", "Highlight"), color: v("--accent-ink", "HighlightText") },
  ".cm-completionDetail": { opacity: "0.75", marginLeft: "0.8em", fontStyle: "normal" },
});

// mount puts an editor holding text into parent. suggest is the address of
// the reference completion, label the accessible name of the text.
function mount(parent, text, { onChange, label, suggest = "/skills/suggest" } = {}) {
  const view = new EditorView({
    parent,
    state: EditorState.create({
      doc: text,
      extensions: [
        EditorState.lineSeparator.of("\n"),
        history(),
        drawSelection(),
        keymap.of([
          ...TOOLS.filter((t) => t[3]).map(([, , run, key]) => ({ key, run })),
          ...completionKeymap, ...historyKeymap, ...defaultKeymap,
        ]),
        markdown({ base: markdownLanguage, completeHTMLTags: false }),
        live,
        autocompletion({ override: [skillSource(suggest)], activateOnTyping: true }),
        showPanel.of(toolbar),
        EditorView.lineWrapping,
        EditorView.contentAttributes.of({ "aria-label": label || "Markdown", "aria-multiline": "true" }),
        theme,
        EditorView.updateListener.of((u) => u.docChanged && onChange && onChange()),
      ],
    }),
  });
  return {
    view,
    getValue: () => view.state.doc.toString(),
    // cursor is the cursor as an offset in characters, a line break (CRLF,
    // CR or LF) counting one: what the split form of the server expects.
    cursor: () => Array.from(view.state.doc.sliceString(0, view.state.selection.main.head).replace(/\r\n?/g, "\n")).length,
    focus: () => view.focus(),
    destroy: () => view.destroy(),
  };
}

window.AnyEditor = { mount };
