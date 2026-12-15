// Rich editor: puts the CodeMirror editor of editor.min.js in place of every
// text area marked data-editor, in a shadow root. The text area stays the
// source when scripts are off or mounting fails. On submit the exact text goes
// in a hidden body_json field (a JSON string), which the server prefers over
// the text area: a form post would turn every line break into CRLF.
(function () {
  "use strict";
  if (!window.AnyEditor || !document.body.attachShadow) { return; }

  function enhance(ta) {
    var form = ta.form;
    if (!form || ta.dataset.mounted) { return; }
    // value folds CRLF to LF; defaultValue (CR kept as &#13;) does not. A value
    // the browser restored after navigation differs from the folded default.
    var text = ta.value === ta.defaultValue.replace(/\r\n?/g, "\n") ? ta.defaultValue : ta.value;
    var label = ta.closest("label");
    var host = document.createElement("div");
    host.className = "ed-host";
    var ed;
    try {
      var root = host.attachShadow({ mode: "open" });
      var point = document.createElement("div");
      root.append(point);
      // after the label, not inside it: a click in a label would go to the text area
      (label || ta).after(host);
      ed = window.AnyEditor.mount(point, text, { label: label ? label.firstChild.textContent.trim() : "Text, markdown" });
    } catch (err) {
      host.remove();
      return;
    }
    ta.dataset.mounted = "1";
    ta.hidden = true;
    host.editor = ed; // for scripts and the browser tests: getValue, cursor, view
    if (label) { label.addEventListener("click", function (e) { if (e.target === label) { ed.focus(); } }); }
    var json = document.createElement("input");
    json.type = "hidden";
    json.name = "body_json";
    form.append(json);

    // The split offset is the editor's cursor. It is set on click, before the
    // browser checks the required field, and the click stops here so the text
    // area handler of outline.js does not overwrite it with the hidden text
    // area's cursor.
    form.addEventListener("click", function (e) {
      var btn = e.target.closest && e.target.closest(".ce-split");
      if (!btn || btn.form !== form) { return; }
      e.stopPropagation();
      // always the cursor, also 0 (refused, never a stale offset)
      var at = form.querySelector("[name=at]");
      if (at) { at.value = ed.cursor(); }
    });
    form.addEventListener("submit", function () {
      var v = ed.getValue();
      json.value = JSON.stringify(v);
      ta.value = v;
    });
  }

  Array.prototype.forEach.call(document.querySelectorAll("textarea[data-editor]"), enhance);
})();
