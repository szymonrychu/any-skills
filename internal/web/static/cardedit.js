// Fills the split offset from the cursor in the body, counted in characters
// (code points), which is what the server cuts at.
(function () {
  var body = document.getElementById("ce-body");
  var at = document.getElementById("ce-at");
  var split = document.getElementById("ce-split");
  if (!body || !at || !split) {
    return;
  }
  split.addEventListener("click", function () {
    at.value = Array.from(body.value.slice(0, body.selectionStart)).length;
  });
})();
