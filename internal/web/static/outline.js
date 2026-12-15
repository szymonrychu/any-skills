// Skill page: keyboard shortcuts, drag and drop and the split cursor. Every
// action submits the same form a button submits, so the server stays the
// source of truth.
(function () {
  "use strict";
  var outline = document.getElementById("outline");
  if (!outline) { return; }

  function cards() { return Array.prototype.slice.call(outline.querySelectorAll(".ol-card")); }

  function submit(id) {
    var form = document.getElementById(id);
    if (!form) { return false; }
    form.requestSubmit();
    return true;
  }

  var MOVES = { ArrowUp: "up", ArrowDown: "down", ArrowLeft: "out", ArrowRight: "in" };

  document.addEventListener("keydown", function (e) {
    if (e.defaultPrevented || e.altKey || e.metaKey || e.repeat || e.isComposing) { return; }
    var card = e.target.closest && e.target.closest(".ol-card");
    if (!card || e.target !== card) { return; }
    var did = false;
    var list = cards();
    var i = list.indexOf(card);
    if (e.key === "Enter" && !e.ctrlKey && !e.shiftKey) {
      var edit = document.getElementById("link-edit-" + card.dataset.id);
      if (edit) { edit.click(); did = true; }
    } else if (e.key in MOVES && e.ctrlKey && !e.shiftKey) {
      did = submit("form-" + MOVES[e.key] + "-" + card.dataset.id);
    } else if ((e.key === "ArrowUp" || e.key === "ArrowDown") && !e.ctrlKey && !e.shiftKey) {
      var next = list[i + (e.key === "ArrowUp" ? -1 : 1)];
      if (next) { next.focus(); did = true; }
    }
    if (did) { e.preventDefault(); }
  });

  // Drag and drop: a dragged card takes its branch along. The upper half of a
  // target places it before the target, the lower half after it and the right
  // third makes it the target's last child.
  var DROPS = ["ol-drop-before", "ol-drop-after", "ol-drop-child"];
  var dragged = null;
  var moving = [];

  function branch(card) {
    var ids = [card.dataset.id];
    for (var i = 0; i < ids.length; i++) {
      cards().forEach(function (c) { if (c.dataset.parent === ids[i]) { ids.push(c.dataset.id); } });
    }
    return ids;
  }

  function clearDrops() {
    cards().forEach(function (c) { c.classList.remove.apply(c.classList, DROPS); });
  }

  function zone(card, e) {
    var r = card.getBoundingClientRect();
    if (card.dataset.parent === "0" || e.clientX > r.left + r.width * 2 / 3) { return "child"; }
    return e.clientY < r.top + r.height / 2 ? "before" : "after";
  }

  function target(e) {
    var card = e.target.closest && e.target.closest(".ol-card");
    if (!card || !dragged || moving.indexOf(card.dataset.id) >= 0) { return null; }
    return card;
  }

  // Positions count the siblings without the dragged card.
  function place(card, where) {
    if (where === "child") { return [card.dataset.id, Number(card.dataset.childrenCount)]; }
    var pos = Number(card.dataset.position) + (where === "after" ? 1 : 0);
    if (dragged.dataset.parent === card.dataset.parent && Number(dragged.dataset.position) < pos) { pos--; }
    return [card.dataset.parent, pos];
  }

  Array.prototype.forEach.call(outline.querySelectorAll(".ol-card a"), function (a) { a.draggable = false; });

  outline.addEventListener("dragstart", function (e) {
    var card = e.target.closest && e.target.closest(".ol-card");
    if (!card || !card.draggable) { return; }
    dragged = card;
    moving = branch(card);
    card.classList.add("ol-dragging");
    e.dataTransfer.effectAllowed = "move";
    e.dataTransfer.setData("text/plain", card.dataset.id);
  });

  outline.addEventListener("dragover", function (e) {
    var card = target(e);
    clearDrops();
    if (!card) { return; }
    e.preventDefault();
    e.dataTransfer.dropEffect = "move";
    card.classList.add("ol-drop-" + zone(card, e));
  });

  outline.addEventListener("drop", function (e) {
    var card = target(e);
    clearDrops();
    var form = document.getElementById("form-move");
    if (!card || !form) { return; }
    e.preventDefault();
    var to = place(card, zone(card, e));
    if (to[0] === dragged.dataset.parent && Number(to[1]) === Number(dragged.dataset.position)) { return; }
    form.action = "/cards/" + dragged.dataset.id + "/move";
    form.querySelector("[name=rev]").value = dragged.dataset.rev;
    form.querySelector("[name=parent]").value = to[0];
    form.querySelector("[name=position]").value = to[1];
    form.requestSubmit();
  });

  outline.addEventListener("dragend", function () {
    clearDrops();
    if (dragged) { dragged.classList.remove("ol-dragging"); }
    dragged = null;
    moving = [];
  });

  // Fill the split offset from the cursor in the text, counted in characters
  // with a line break as one, which is what the server converts from.
  outline.addEventListener("click", function (e) {
    var btn = e.target.closest && e.target.closest(".ce-split");
    if (!btn) { return; }
    var form = btn.form;
    var body = form && form.querySelector("textarea[name=body]");
    var at = form && form.querySelector("[name=at]");
    if (body && at && body.selectionStart > 0) {
      at.value = Array.from(body.value.slice(0, body.selectionStart).replace(/\r\n?/g, "\n")).length;
    }
  });
})();
