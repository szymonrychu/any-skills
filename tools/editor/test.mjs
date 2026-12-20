// Browser tests of the web UI: the rich editor on the real skill page, the
// graph page, and both under the real CSP. Starts `any-skills serve` with
// SQLite and the local principal, fills it through the HTTP API, then drives
// one browser with Playwright.
//
// Usage: SERVER_BIN=/path/to/any-skills BROWSER=chromium|firefox|webkit node test.mjs
// (mise run test:browser builds the binary and runs this).
import { chromium, firefox, webkit } from "playwright-core";
import { spawn } from "node:child_process";
import { mkdirSync, mkdtempSync, rmSync } from "node:fs";
import net from "node:net";
import os from "node:os";
import path from "node:path";
import assert from "node:assert/strict";

const engines = { chromium, firefox, webkit };
const which = process.env.BROWSER || "chromium";
const engine = engines[which];
if (!engine) throw new Error("BROWSER must be chromium, firefox or webkit");
const bin = process.env.SERVER_BIN;
if (!bin) throw new Error("SERVER_BIN is not set");
// FAKE_BIN is tools/browserfake: the same UI on a fake GitHub, for the import steps.
const fakeBin = process.env.FAKE_BIN;
if (!fakeBin) throw new Error("FAKE_BIN is not set");
// SHOTS, when set, is the folder the import steps save screenshots to.
const shots = process.env.SHOTS;
if (shots) mkdirSync(shots, { recursive: true });

// ---- server -------------------------------------------------------------

const freePort = () => new Promise((res, rej) => {
  const s = net.createServer();
  s.once("error", rej);
  s.listen(0, "127.0.0.1", () => { const { port } = s.address(); s.close(() => res(port)); });
});
const port = await freePort();
const base = `http://127.0.0.1:${port}`;
const dir = mkdtempSync(path.join(os.tmpdir(), "any-skills-browser-"));
const srv = spawn(bin, ["serve", "--listen", `127.0.0.1:${port}`], {
  env: { ...process.env, ANY_SKILLS_DATABASE__URL: "file:" + path.join(dir, "test.db") },
  stdio: ["ignore", "inherit", "inherit"],
});
const fakePort = await freePort();
const fakeBase = `http://127.0.0.1:${fakePort}`;
const fake = spawn(fakeBin, ["-listen", `127.0.0.1:${fakePort}`, "-db", "file:" + path.join(dir, "fake.db")], { stdio: ["ignore", "inherit", "inherit"] });
// The same UI behind a sign-in whose sessions last 4 seconds, for the step that lets a session end.
const sessionTTL = 4000;
const signPort = await freePort();
const signBase = `http://127.0.0.1:${signPort}`;
const sign = spawn(fakeBin, ["-listen", `127.0.0.1:${signPort}`, "-db", "file:" + path.join(dir, "sign.db"), "-oidc-ttl", `${sessionTTL}ms`], { stdio: ["ignore", "inherit", "inherit"] });
const stop = () => { srv.kill(); fake.kill(); sign.kill(); rmSync(dir, { recursive: true, force: true }); };

async function ready() {
  for (const b of [base, fakeBase, signBase]) {
    let up = false;
    for (let i = 0; i < 100 && !up; i++) {
      try { up = (await fetch(b + "/readyz")).ok; } catch { /* not yet */ }
      if (!up) await new Promise((r) => setTimeout(r, 100));
    }
    if (!up) throw new Error("server not ready: " + b);
  }
}

async function api(method, p, body) {
  const r = await fetch(base + "/api/v1" + p, {
    method, headers: body === undefined ? {} : { "Content-Type": "application/json" },
    body: body === undefined ? undefined : JSON.stringify(body),
  });
  const t = await r.text();
  if (!r.ok) throw new Error(`${method} ${p}: ${r.status} ${t}`);
  return t ? JSON.parse(t) : null;
}

// ---- data ---------------------------------------------------------------

const CRLF_BODY = "Intro with **bold**,\u00A0*em* and `[[skill:baz-qux]]` in code.\r\n" +
  "a lone\rCR inside\r\n" +
  "See [[skill:foo-bar]] and \\[[skill:foo-bar]] here.\r\n" +
  "\tTabbed line with trailing spaces   \r\n" +
  "- item one\r\n" +
  "- item \uFEFF two \u{1F600}\r\n" +
  "end of crlf card";
const LF_BODY = "Plain LF text.\n\n```\n[[skill:foo-bar]] in a fence\n```\n\nAfter the fence with ~~strike~~.\nend of lf card";
const MIXED_BODY = "line one\r\nline two\nline three\rstill\u00A0three\r\nend of mixed card";
// A description that would run script if the completion put it into HTML.
const HOSTILE = "<script>window.PWN=1</script><img src=x onerror=\"window.PWN=2\">\"'><svg onload=\"window.PWN=3\"> \u202Ertl\u200Bzw\u2060wj";
const BYTES_MD = "# Bytes\n\nTop text.\n\n" +
  "## CRLF card\r\n\r\n" + CRLF_BODY + "\r\n\r\n" +
  "## LF card\n\n" + LF_BODY + "\n\n" +
  "## Mixed card\r\n\r\n" + MIXED_BODY + "\n";

async function seed() {
  await api("POST", "/categories", { name: "tools" });
  for (const [name, description] of [["foo-bar", "Foo bar skill"], ["baz-qux", "Baz qux skill"], ["bar-tender", "Bar tender"], ["deploy-pin", "Pin and deploy"]]) {
    await api("POST", "/skills", { name, description, category: "tools", markdown: `# ${name}\n\n${description}.\n` });
  }
  await api("PUT", "/tools/any-agents", { tools: [{ name: "session_search", description: "Search sessions" }, { name: "run_create", description: "Start a run" }] });
  await api("POST", "/skills", { name: "bytes", description: "Exact bytes", category: "tools", markdown: BYTES_MD });
  await api("POST", "/skills", { name: "xss-probe", description: HOSTILE, category: "tools", markdown: "# xss-probe\n\nProbe.\n" });
  await api("POST", "/skills", { name: "notes", description: "Notes", category: "tools", markdown: "# Notes\n\nTop.\n\n## Scratch\n\nx\n" });
  await api("POST", "/skills", { name: "diagram", description: "Diagram", category: "tools", markdown: "# Diagram\n\nTop.\n\n## Flow\n\n```mermaid\nflowchart TD\n  A-->B\n```\n" });
  await api("POST", "/skills", { name: "splitme", description: "Split", category: "tools", markdown: "# Splitme\n\nTop.\n\n## Part\r\n\r\na\u{1F600}b\r\nfirstsecond\r\n" });
}
const draft = (name) => api("GET", `/skills/${name}/draft`);
const cardOf = (d, title) => { const c = d.cards.find((x) => x.title === title); assert.ok(c, "card " + title); return c; };
async function publish(name) {
  const d = await draft(name);
  await api("POST", `/skills/${name}/publish`, { draft_rev: d.draft_rev, note: "browser test", override: true });
  return (await api("GET", `/skills/${name}`)).markdown;
}

// ---- steps --------------------------------------------------------------

const results = [];
const step = async (name, fn) => {
  try { await fn(); results.push(["PASS", name]); } catch (e) { results.push(["FAIL", name, String(e && e.message).split("\n")[0]]); }
};

// watch collects CSP violations (also inside shadow roots) and console errors.
async function watch(page) {
  const errors = [];
  page.on("console", (m) => m.type() === "error" && errors.push(m.text()));
  page.on("pageerror", (e) => errors.push(String(e)));
  await page.addInitScript(() => {
    window.__v = [];
    const rec = (e) => window.__v.push(e.violatedDirective + " " + e.blockedURI);
    document.addEventListener("securitypolicyviolation", rec, true);
    const attach = Element.prototype.attachShadow;
    Element.prototype.attachShadow = function (o) { const r = attach.call(this, o); r.addEventListener("securitypolicyviolation", rec, true); return r; };
  });
  return errors;
}
async function clean(page, errors, what) {
  const v = await page.evaluate(() => window.__v || []);
  assert.deepEqual(v, [], what + ": CSP violations " + JSON.stringify(v));
  assert.deepEqual(errors, [], what + ": console errors " + JSON.stringify(errors));
}

const editURL = (skill, id) => `${base}/skills/${skill}?card=${id}&edit=1#card-${id}`;
const content = (page) => page.locator(".ed-host .cm-content");
const value = (page) => page.evaluate(() => document.querySelector(".ed-host").editor.getValue());
const setDoc = (page, text) => page.evaluate((text) => {
  const v = document.querySelector(".ed-host").editor.view;
  v.dispatch({ changes: { from: 0, to: v.state.doc.length, insert: text }, selection: { anchor: text.length } });
  v.focus();
}, text);
const setCursor = (page, pos) => page.evaluate((pos) => {
  const v = document.querySelector(".ed-host").editor.view;
  v.dispatch({ selection: { anchor: pos < 0 ? v.state.doc.length : pos } });
  v.focus();
}, pos);
const head = (page) => page.evaluate(() => document.querySelector(".ed-host").editor.view.state.selection.main.head);

async function openEditor(page, skill, id) {
  await page.goto(editURL(skill, id));
  await content(page).waitFor({ timeout: 10000 });
}

// save clicks Save and returns the posted form, after the page that follows.
async function save(page) {
  const [req] = await Promise.all([
    page.waitForRequest((r) => r.method() === "POST" && /\/cards\/\d+\/save$/.test(r.url())),
    page.locator("form.ce button.primary").click(),
  ]);
  await page.waitForLoadState("load");
  return new URLSearchParams(req.postData() || "");
}

// runImport drives the import pages on the fake GitHub: scan, pick, import, the
// source line of a skill page and a refused scan, all under the real CSP.
async function runImport(browser) {
  const ctx = await browser.newContext({ viewport: { width: 1100, height: 1000 }, colorScheme: "light" });
  const page = await ctx.newPage();
  const errors = await watch(page);
  const L = (s) => `${which}: ${s}`;
  const shot = async (name) => { if (shots) await page.screenshot({ path: path.join(shots, `${which}-${name}.png`), fullPage: true }); };
  const scan = async (repo, version, folder = "") => {
    await page.goto(fakeBase + "/import");
    await page.fill("input[name=repo]", repo);
    await page.fill("input[name=version]", version);
    await page.fill("input[name=folder]", folder);
    await Promise.all([page.waitForURL(/\/import\/scan$/), page.click("#form-scan button[type=submit]")]);
  };

  await step(L("import: the form is under the CSP, with no console errors"), async () => {
    await page.goto(fakeBase + "/import");
    await page.locator("#form-scan").waitFor();
    await shot("import-form");
    await clean(page, errors, "import form");
  });

  await step(L("import: a scan at v1 lists every skill, new and update ticked"), async () => {
    await scan("example-org/skills", "v1");
    await page.locator("#form-import").waitFor();
    assert.ok(await page.locator("input[name=pick][value='engineering/tdd']").isChecked());
    assert.equal(await page.locator("input[name=pick]").count(), 4);
    assert.match(await page.locator("body").innerText(), /not strict YAML/);
    assert.equal(await page.locator("input[name=sha]").inputValue(), "a".repeat(40));
    await shot("scan-v1");
    await clean(page, errors, "scan page");
  });

  await step(L("import: picked skills are imported and the result lists each"), async () => {
    await page.fill("input[name='category:misc/notes']", "notes-cat");
    await page.uncheck("input[name=pick][value='misc/same']");
    await Promise.all([page.waitForURL(/\/import$/), page.click("#form-import button[type=submit]")]);
    await page.locator("#results").waitFor();
    const text = await page.locator("#results").innerText();
    for (const p of ["engineering/tdd", "engineering/review", "misc/notes"]) assert.ok(text.includes(p), p);
    assert.ok(!text.includes("misc/same"));
    assert.ok((text.match(/imported/g) || []).length >= 3);
    await shot("result-v1");
    await clean(page, errors, "result page");
  });

  await step(L("import: a scan at v2 shows update, new, unchanged and blocked"), async () => {
    await scan("example-org/skills", "v2");
    await page.locator("#form-import").waitFor();
    const text = await page.locator("#form-import").innerText();
    assert.match(text, /update/);
    assert.match(text, /blocked/);
    assert.match(text, /unchanged/);
    assert.match(text, /new/);
    assert.equal(await page.locator("input[name=pick][value='engineering/tdd']").isChecked(), true);
    assert.equal(await page.locator("input[name=pick][value='tools/bad']").count(), 0);
    await shot("scan-v2");
    await clean(page, errors, "scan v2");
  });

  await step(L("import: the skill page links to GitHub at the imported commit"), async () => {
    await page.goto(fakeBase + "/skills/tdd");
    const a = page.locator("p.source a[rel='noopener noreferrer']");
    assert.equal(await a.getAttribute("href"), "https://github.com/" + "example-org/skills" + "/tree/" + "a".repeat(40) + "/engineering/tdd");
    await shot("skill-source");
    await Promise.all([page.waitForURL(/\/import\?/), page.click("text=Look for another version")]);
    assert.equal(await page.locator("input[name=repo]").inputValue(), "example-org/skills");
    assert.equal(await page.locator("input[name=folder]").inputValue(), "engineering/tdd");
    await clean(page, errors, "skill page with a source");
  });

  await step(L("import: an unknown version shows the text and keeps the values"), async () => {
    await scan("example-org/skills", "v9", "misc");
    const text = await page.locator("main").innerText();
    assert.match(text, /has no tag, branch or commit "v9"/);
    assert.equal(await page.locator("input[name=version]").inputValue(), "v9");
    assert.equal(await page.locator("input[name=folder]").inputValue(), "misc");
    await shot("scan-error");
    const v = await page.evaluate(() => window.__v || []);
    assert.deepEqual(v, [], "CSP violations");
  });
  await ctx.close();
}

// runSession lets the web session end while an editor is open: the save is
// answered with a page that keeps the text, and after a new sign-in in another
// tab "Send again" saves it byte for byte. Also an htmx POST, which must show the page.
async function runSession(browser) {
  const ctx = await browser.newContext({ viewport: { width: 1100, height: 1000 }, colorScheme: "light" });
  const page = await ctx.newPage();
  const L = (s) => `${which}: ${s}`;
  const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
  const isSave = (r) => r.method() === "POST" && /\/cards\/\d+\/save$/.test(r.url());
  let sent, id;

  await step(L("session: sign in, open the editor on a card with CRLF, change the text"), async () => {
    await page.goto(signBase + "/skills/notes");
    const hrefs = await page.locator("a[href*='edit=1']").evaluateAll((a) => a.map((x) => x.getAttribute("href")));
    id = /card=(\d+)/.exec(hrefs.at(-1))[1]; // the last card is "Crlf"
    await page.goto(`${signBase}/skills/notes?card=${id}&edit=1#card-${id}`);
    await content(page).waitFor({ timeout: 10000 });
    await setDoc(page, (await value(page)) + " typed é世\u{1F600} <b>&</b>");
  });

  await step(L("session: a save after the session ended answers 401 and keeps the text"), async () => {
    await sleep(sessionTTL + 1500);
    const [req] = await Promise.all([page.waitForRequest(isSave), page.locator("form.ce button.primary").click()]);
    sent = new URLSearchParams(req.postData() || "");
    assert.ok(sent.get("body_json").includes("typed"), "the editor posts its text");
    assert.equal((await req.response()).status(), 401);
    await page.getByText("Nothing was saved").waitFor();
    assert.equal(await page.locator("input[name=body_json]").inputValue(), sent.get("body_json"));
  });

  await step(L("session: an htmx POST shows the same page, CR and LF kept"), async () => {
    const crlf = "from htmx\r\nsecond\rlone CR\n\ttab \u00e9\u{1F600} <b>&\"'";
    await page.evaluate(([id, fields, text]) => {
      const csrf = document.querySelector("input[name=csrf]").value;
      return htmx.ajax("POST", `/cards/${id}/save`, { target: "body", swap: "innerHTML", values: { ...fields, csrf, body_json: text } });
    }, [id, Object.fromEntries(sent), crlf]);
    await page.waitForFunction((t) => document.querySelector("input[name=body_json]")?.value === t, crlf);
    assert.ok(await page.getByText("Nothing was saved").isVisible());
    // Put the typed text back for the next step.
    await page.evaluate((v) => { document.querySelector("input[name=body_json]").value = v; }, sent.get("body_json"));
  });

  await step(L("session: sign in again in a new tab, then Send again saves the exact text"), async () => {
    const [popup] = await Promise.all([ctx.waitForEvent("page"), page.getByRole("link", { name: /Sign in in a new tab/ }).click()]);
    await popup.waitForLoadState("load");
    assert.equal(new URL(popup.url()).pathname, "/");
    await popup.close();
    const [req] = await Promise.all([page.waitForRequest(isSave), page.getByRole("button", { name: "Send again" }).click()]);
    const again = new URLSearchParams(req.postData() || "");
    for (const k of ["body_json", "rev", "title"]) assert.equal(again.get(k), sent.get(k), k);
    assert.equal((await req.response()).status(), 303);
    await page.waitForLoadState("load");
    await page.goto(`${signBase}/skills/notes?card=${id}&edit=1#card-${id}`);
    await content(page).waitFor({ timeout: 10000 });
    assert.equal(await value(page), JSON.parse(sent.get("body_json")));
    assert.ok(JSON.parse(sent.get("body_json")).includes("\r\n"), "the card kept its CRLF");
  });
  await ctx.close();
}

async function runDensity(browser) {
  const L = (s) => `${which}: ${s}`;
  await api("POST", "/skills", { name: "density-gone", description: "Deleted", category: "tools", markdown: "# density-gone\n\nx.\n" });
  await api("DELETE", `/skills/density-gone?rev=${(await draft("density-gone")).rev}`);
  await publish("foo-bar");
  const pages = [
    ["home", base + "/"],
    ["skill", base + "/skills/foo-bar"],
    ["graph", base + "/graph"],
    ["history", base + "/history"],
    ["import", fakeBase + "/import"],
    ["deleted", base + "/deleted"],
    ["versions", base + "/skills/foo-bar/versions"],
  ];
  const sizes = [[360, 800], [768, 1024], [1280, 800]];
  await step(L("density: no overflow, rows of 72px or less and inputs of 16px or more on the main pages"), async () => {
    const bad = [];
    for (const [width, height] of sizes) {
      const ctx = await browser.newContext({ viewport: { width, height }, colorScheme: "light" });
      const page = await ctx.newPage();
      for (const [name, url] of pages) {
        if (name === "import") {
          await page.goto(fakeBase + "/import");
          await page.fill("input[name=repo]", "example-org/skills");
          await page.fill("input[name=version]", "v1");
          await Promise.all([page.waitForURL(/\/import\/scan$/), page.click("#form-scan button[type=submit]")]);
          await page.locator("#form-import").waitFor();
        } else {
          await page.goto(url);
          if (name === "graph") await page.locator("#gstat").filter({ hasText: /skills/ }).waitFor({ timeout: 10000 });
        }
        const m = await page.evaluate(() => {
          const h = (el) => (el ? el.getBoundingClientRect().height : 0);
          const fonts = [...document.querySelectorAll("input:not([type=checkbox]):not([type=radio]):not([type=hidden]):not([type=file]), select, textarea")]
            .filter((el) => el.offsetParent !== null)
            .map((el) => parseFloat(getComputedStyle(el).fontSize));
          return {
            overflow: document.documentElement.scrollWidth - document.documentElement.clientWidth,
            row: Math.max(h(document.querySelector("main tr")), h(document.querySelector(".skills li"))),
            font: fonts.length ? Math.min(...fonts) : 99,
            tableX: (() => { const t = document.querySelector("main table"); return t && t.scrollWidth > t.clientWidth ? getComputedStyle(t).overflowX : "auto"; })(),
          };
        });
        const at = `${name} at ${width}`;
        if (m.overflow > 0) bad.push(`${at}: overflows by ${m.overflow}px`);
        if (m.row > 72) bad.push(`${at}: first row is ${m.row}px`);
        if (name === "deleted" && width === 360 && m.tableX !== "auto") bad.push(`${at}: wide table is ${m.tableX}, not scrollable`);
        if (width === 360 && m.font < 16) bad.push(`${at}: input font ${m.font}px`);
      }
      await ctx.close();
    }
    assert.ok(bad.length === 0, bad.join("; "));
  });
  await step(L("home: no h1 in main, one-line rows of 36px or less, category Rename and Delete behind a disclosure"), async () => {
    const ctx = await browser.newContext({ viewport: { width: 1280, height: 800 }, colorScheme: "light" });
    const page = await ctx.newPage();
    await page.goto(base + "/");
    const m = await page.evaluate(() => ({
      h1: document.querySelectorAll("main h1").length,
      row: Math.min(...[...document.querySelectorAll(".skills li")].map((el) => el.getBoundingClientRect().height)),
      forms: document.querySelectorAll(".cat details.catforms form").length,
      open: document.querySelectorAll(".cat details.catforms[open]").length,
    }));
    assert.equal(m.h1, 0, "h1 in main");
    assert.ok(m.row <= 36, `row ${m.row}px`);
    assert.ok(m.forms >= 2 && m.open === 0, "category forms not behind a closed disclosure: " + JSON.stringify(m));
    assert.ok(!(await page.locator(".cat details.catforms form").first().isVisible()), "forms visible before opening");
    await page.locator(".cat details.catforms summary").first().click();
    assert.ok(await page.locator(".cat details.catforms form").first().isVisible(), "disclosure opens the forms");
    await ctx.close();
  });
  await step(L("e-paper: ?theme=epaper sets black on white without transitions, persists, and ?theme=standard clears it"), async () => {
    const ctx = await browser.newContext({ viewport: { width: 1280, height: 800 }, colorScheme: "dark" });
    const page = await ctx.newPage();
    const read = () => page.evaluate(() => {
      const b = document.querySelector("button");
      const s = getComputedStyle(document.body);
      return { contrast: document.documentElement.dataset.contrast, color: s.color, bg: s.backgroundColor, td: b ? getComputedStyle(b).transitionDuration : "" };
    });
    await page.goto(base + "/?theme=epaper");
    const on = await read();
    assert.equal(on.contrast, "epaper");
    assert.equal(on.color, "rgb(0, 0, 0)");
    assert.equal(on.bg, "rgb(255, 255, 255)");
    assert.equal(on.td, "0s");
    await page.goto(base + "/graph");
    assert.equal((await read()).contrast, "epaper", "not persisted");
    await page.goto(base + "/?theme=standard");
    assert.equal((await read()).contrast, undefined, "theme=standard left data-contrast");
    await ctx.close();
  });
}

async function run() {
  const browser = await engine.launch();
  const ctx = await browser.newContext({ viewport: { width: 1100, height: 1000 }, colorScheme: "light" });
  const page = await ctx.newPage();
  const errors = await watch(page);
  const L = (s) => `${which}: ${s}`;
  const d0 = await draft("bytes");
  const crlf = cardOf(d0, "CRLF card"), lf = cardOf(d0, "LF card"), mixed = cardOf(d0, "Mixed card");

  await step(L("the seeded cards hold CRLF, LF and mixed line endings"), async () => {
    assert.equal(crlf.body, CRLF_BODY);
    assert.equal(lf.body, LF_BODY);
    assert.equal(mixed.body, MIXED_BODY);
  });

  await step(L("mounts in a shadow root in place of the text area, with a body_json field"), async () => {
    await openEditor(page, "bytes", crlf.id);
    const r = await page.evaluate(() => {
      const h = document.querySelector(".ed-host"), ta = document.querySelector("textarea[data-editor]");
      return { shadow: !!h.shadowRoot, hidden: ta.hidden, json: document.querySelectorAll("form.ce input[name=body_json]").length };
    });
    assert.deepEqual(r, { shadow: true, hidden: true, json: 1 });
  });

  await step(L("exact text in the editor for CRLF, LF and mixed cards"), async () => {
    for (const c of [crlf, lf, mixed]) {
      await openEditor(page, "bytes", c.id);
      assert.equal(await value(page), c.body, c.title);
    }
  });

  await step(L("rich look: bold, italic, inline code, list, fence, strike"), async () => {
    await openEditor(page, "bytes", crlf.id);
    const n = (sel) => page.locator(".ed-host " + sel).count();
    for (const sel of [".cm-strong", ".cm-em", ".cm-icode", ".cm-listmark"]) assert.ok(await n(sel) >= 1, sel);
    await openEditor(page, "bytes", lf.id);
    assert.ok(await n(".cm-codeblock") >= 3, "code block lines");
    assert.ok(await n(".cm-fence") >= 2, "fence lines");
    assert.ok(await n(".cm-strike") >= 1, "strike");
  });

  await step(L("markers hidden off the cursor line, shown on it"), async () => {
    await openEditor(page, "bytes", crlf.id);
    await setCursor(page, -1);
    let t = await content(page).innerText();
    assert.ok(!t.includes("**bold**") && !t.includes("`[[skill"), "hidden: " + JSON.stringify(t.slice(0, 80)));
    await setCursor(page, 3);
    t = await content(page).innerText();
    assert.ok(t.includes("**bold**") && t.includes("*em*"), "shown: " + JSON.stringify(t.slice(0, 80)));
  });

  await step(L("chips for references outside code only, not escaped"), async () => {
    await openEditor(page, "bytes", crlf.id);
    await setCursor(page, -1);
    assert.equal(await page.locator(".ed-host .cm-chip").count(), 1, "crlf card");
    assert.equal(await page.locator(".ed-host .cm-chip").textContent(), "foo-bar");
    await openEditor(page, "bytes", lf.id);
    assert.equal(await page.locator(".ed-host .cm-chip").count(), 0, "none in a fence");
  });

  await step(L("the cursor skips a chip, Backspace removes it whole, undo brings it back"), async () => {
    await openEditor(page, "bytes", crlf.id);
    const ref = "[[skill:foo-bar]]";
    const s = CRLF_BODY.indexOf(ref), e = s + ref.length;
    await setCursor(page, s);
    await page.keyboard.press("ArrowRight");
    assert.equal(await head(page), e);
    await page.keyboard.press("ArrowLeft");
    assert.equal(await head(page), s);
    await page.keyboard.press("ArrowRight");
    await page.keyboard.press("Backspace");
    assert.equal(await value(page), CRLF_BODY.slice(0, s) + CRLF_BODY.slice(e));
    await page.keyboard.press("ControlOrMeta+z");
    assert.equal(await value(page), CRLF_BODY);
  });

  const notes = cardOf(await draft("notes"), "Scratch");
  const items = page.locator(".ed-host .cm-tooltip-autocomplete li");

  await step(L("completion by keyboard inserts [[skill:name]] and a chip"), async () => {
    await openEditor(page, "notes", notes.id);
    await setDoc(page, "");
    await page.keyboard.type("see [[ba", { delay: 20 });
    await items.first().waitFor({ timeout: 5000 });
    await page.waitForTimeout(400); // the query for the last key (debounced) has answered
    assert.equal(await items.count(), 3);
    await page.keyboard.press("ArrowDown");
    await page.keyboard.press("Enter");
    assert.match(await value(page), /^see \[\[skill:(bar-tender|baz-qux|foo-bar)\]\]$/);
    assert.equal(await page.locator(".ed-host .cm-chip").count(), 1);
  });

  await step(L("typing [[tool:any offers the tools of the registry and a pick inserts the full token"), async () => {
    await openEditor(page, "notes", notes.id);
    await setDoc(page, "");
    await page.keyboard.type("use [[tool:any", { delay: 20 });
    await items.first().waitFor({ timeout: 5000 });
    await page.waitForTimeout(400);
    const labels = await items.allTextContents();
    assert.ok(labels.some((t) => t.includes("any-agents/session_search")), JSON.stringify(labels));
    await page.keyboard.type("-agents/session");
    await page.waitForTimeout(400);
    await page.keyboard.press("Enter");
    assert.equal(await value(page), "use [[tool:any-agents/session_search]]");
  });

  await step(L("completion by mouse, then the saved card shows the reference as a link"), async () => {
    await openEditor(page, "notes", notes.id);
    await setDoc(page, "");
    await page.keyboard.type("use [[dep", { delay: 20 });
    await items.first().waitFor({ timeout: 5000 });
    await page.waitForTimeout(400);
    await items.first().click({ timeout: 5000 });
    assert.equal(await value(page), "use [[skill:deploy-pin]]");
    await save(page);
    const d = await draft("notes");
    assert.equal(cardOf(d, "Scratch").body, "use [[skill:deploy-pin]]");
    assert.deepEqual(d.mentions, ["deploy-pin"]);
    assert.equal(await page.locator(`#card-${notes.id} .ol-body a[href="/skills/deploy-pin"]`).count(), 1);
  });

  await step(L("a reference follows a rename; a save without typing keeps it a reference"), async () => {
    const rename = async (from, to) => {
      const d = await draft(from);
      await api("PATCH", `/skills/${from}`, { rev: d.rev, name: to });
    };
    await rename("deploy-pin", "deploy-pinned");
    await openEditor(page, "notes", notes.id);
    assert.equal(await page.locator(".ed-host .cm-chip").textContent(), "deploy-pinned");
    assert.equal(await value(page), "use [[skill:deploy-pinned]]");
    const before = cardOf(await draft("notes"), "Scratch");
    const form = await save(page);
    assert.equal(JSON.parse(form.get("body_json")), "use [[skill:deploy-pinned]]");
    const after = cardOf(await draft("notes"), "Scratch");
    assert.deepEqual([after.rev, after.body, after.mentions], [before.rev, before.body, ["deploy-pinned"]]);
    // still the stored id form: renaming back shows the old name again
    await rename("deploy-pinned", "deploy-pin");
    assert.equal(cardOf(await draft("notes"), "Scratch").body, "use [[skill:deploy-pin]]");
  });

  await step(L("completion shows a hostile description as text, one request per pause"), async () => {
    await openEditor(page, "notes", notes.id);
    await setDoc(page, "");
    let requests = 0;
    const count = (r) => { if (r.url().includes("/skills/suggest")) requests++; };
    page.on("request", count);
    const t0 = Date.now();
    await page.keyboard.type("[[xss-probe", { delay: 15 });
    const typing = Date.now() - t0;
    await items.first().waitFor({ timeout: 5000 });
    await page.waitForTimeout(400);
    page.off("request", count);
    assert.ok(requests >= 1 && requests <= Math.ceil(typing / 150) + 1, `${requests} requests while typing for ${typing} ms`);
    assert.equal(await page.locator(".ed-host .cm-completionDetail").first().textContent(), HOSTILE);
    const r = await page.evaluate(() => ({ pwn: window.PWN, img: document.querySelector(".ed-host").shadowRoot.querySelectorAll("img, svg, script").length }));
    assert.deepEqual(r, { pwn: undefined, img: 0 });
    await page.keyboard.press("Escape");
    assert.deepEqual(await page.evaluate(() => window.__v), [], "CSP violations");
  });

  await step(L("the toolbar's Skill button opens the completion"), async () => {
    await openEditor(page, "notes", notes.id);
    await setDoc(page, "");
    await page.locator(".ed-host .cm-tool[data-tool=skill]").click();
    await items.first().waitFor({ timeout: 5000 });
    assert.equal(await value(page), "[[");
    await page.keyboard.press("Escape");
  });

  await step(L("the toolbar's Bold button wraps the selection"), async () => {
    await openEditor(page, "notes", notes.id);
    await setDoc(page, "word");
    await page.evaluate(() => { const v = document.querySelector(".ed-host").editor.view; v.dispatch({ selection: { anchor: 0, head: 4 } }); });
    await page.locator(".ed-host .cm-tool[data-tool=b]").click();
    assert.equal(await value(page), "**word**");
  });

  await step(L("no completion inside code"), async () => {
    await openEditor(page, "notes", notes.id);
    await setDoc(page, "```\n");
    await page.keyboard.type("[[ba", { delay: 20 });
    await page.waitForTimeout(500);
    assert.equal(await page.locator(".ed-host .cm-tooltip-autocomplete").count(), 0, "fence");
    await setDoc(page, "`x`");
    await setCursor(page, 2);
    await page.keyboard.type("[[ba", { delay: 20 });
    await page.waitForTimeout(500);
    assert.equal(await page.locator(".ed-host .cm-tooltip-autocomplete").count(), 0, "inline");
  });

  await step(L("undo of typed text"), async () => {
    await openEditor(page, "notes", notes.id);
    await setDoc(page, "");
    await page.waitForTimeout(700);
    await page.keyboard.type("abc");
    await page.keyboard.press("ControlOrMeta+z");
    assert.equal(await value(page), "");
  });

  // Firefox drops the clipboardData of a synthetic ClipboardEvent (getData
  // returns ""), and a real paste needs the system clipboard, which the test
  // driver cannot fill with CR bytes. A driver limit, not an editor fault.
  if (which === "firefox") results.push(["SKIP", L("paste keeps the bytes"), "Firefox ignores clipboardData of a synthetic paste event"]);
  else await step(L("paste keeps the bytes"), async () => {
    await openEditor(page, "notes", notes.id);
    await setDoc(page, "");
    await page.evaluate(() => {
      const t = document.querySelector(".ed-host").editor.view.contentDOM, dt = new DataTransfer();
      dt.setData("text/plain", "p\r\nq\n[[skill:foo-bar]]\t ");
      t.dispatchEvent(new ClipboardEvent("paste", { clipboardData: dt, bubbles: true, cancelable: true }));
    });
    const got = await value(page);
    assert.equal(got, "p\r\nq\n[[skill:foo-bar]]\t ", JSON.stringify(got));
  });

  await step(L("Tab leaves the editor"), async () => {
    await openEditor(page, "notes", notes.id);
    await setDoc(page, "x");
    const inside = () => page.evaluate(() => document.querySelector(".ed-host").shadowRoot.activeElement !== null);
    assert.ok(await inside(), "focus starts inside");
    await page.keyboard.press("Tab");
    assert.ok(!(await inside()), "focus left");
    assert.equal(await value(page), "x");
  });

  await step(L("styles are adopted style sheets, no <style> element"), async () => {
    await openEditor(page, "notes", notes.id);
    const r = await page.evaluate(() => {
      const h = document.querySelector(".ed-host");
      return { tags: document.querySelectorAll("style").length + h.shadowRoot.querySelectorAll("style").length, adopted: h.shadowRoot.adoptedStyleSheets.length };
    });
    assert.equal(r.tags, 0);
    assert.ok(r.adopted > 0);
  });

  await step(L("light and dark colours come from the page's CSS variables"), async () => {
    await openEditor(page, "notes", notes.id);
    const bg = () => page.evaluate(() => getComputedStyle(document.querySelector(".ed-host").shadowRoot.querySelector(".cm-editor")).backgroundColor);
    const surface = () => page.evaluate(() => {
      const probe = document.body.appendChild(document.createElement("i"));
      probe.style.color = "var(--surface)";
      const c = getComputedStyle(probe).color;
      probe.remove();
      return c;
    });
    const light = await bg();
    const lightSurface = await surface();
    await page.emulateMedia({ colorScheme: "dark" });
    const dark = await bg();
    const darkSurface = await surface();
    await page.emulateMedia({ colorScheme: "light" });
    assert.equal(light, lightSurface);
    assert.equal(dark, darkSurface);
    assert.notEqual(light, dark);
  });

  await step(L("a mermaid fence is drawn on the skill page and the version page, under the CSP"), async () => {
    await publish("diagram");
    const p = await ctx.newPage();
    const errs = await watch(p);
    for (const u of ["/skills/diagram", "/skills/diagram/versions/1"]) {
      await p.goto(base + u);
      await p.waitForSelector("figure.mermaid svg");
      await clean(p, errs, u);
    }
    await p.close();
  });

  await step(L("zero CSP violations and console errors on the skill page"), () => clean(page, errors, "skill page"));

  await step(L("a stale save shows my text, bytes kept, in the editor again"), async () => {
    await openEditor(page, "notes", notes.id);
    const n = errors.length;
    const c = cardOf(await draft("notes"), "Scratch");
    await api("PATCH", `/cards/${c.id}`, { rev: c.rev, body: "changed elsewhere" });
    await setDoc(page, "mine\r\nwith CRLF\tand tab ");
    await page.locator("form.ce button.primary").click();
    await page.waitForLoadState("load");
    await content(page).waitFor({ timeout: 10000 });
    assert.equal(await page.locator("h1").textContent(), "Nothing was saved");
    assert.equal(await value(page), "mine\r\nwith CRLF\tand tab ");
    assert.deepEqual(await page.evaluate(() => window.__v), [], "CSP violations on the stale page");
    // the browser logs the page's own status 409; any other error stays
    const rest = errors.splice(n).filter((e) => !/status of 409/.test(e));
    errors.push(...rest);
  });

  await step(L("save without an edit posts the exact bytes and changes nothing"), async () => {
    const before = await draft("bytes");
    await openEditor(page, "bytes", crlf.id);
    const form = await save(page);
    assert.equal(JSON.parse(form.get("body_json")), CRLF_BODY);
    const after = await draft("bytes");
    assert.equal(after.draft_rev, before.draft_rev);
    assert.deepEqual(after.cards.map((c) => [c.id, c.rev, c.body]), before.cards.map((c) => [c.id, c.rev, c.body]));
  });

  await step(L("save after an edit changes only that card, byte for byte"), async () => {
    const m1 = await publish("bytes");
    const before = await draft("bytes");
    await openEditor(page, "bytes", crlf.id);
    await setCursor(page, -1);
    await page.keyboard.type(" more");
    const form = await save(page);
    assert.equal(JSON.parse(form.get("body_json")), CRLF_BODY + " more");
    const after = await draft("bytes");
    for (const c of before.cards) {
      const n = after.cards.find((x) => x.id === c.id);
      if (c.id === crlf.id) {
        assert.equal(n.body, CRLF_BODY + " more");
        assert.ok(n.rev > c.rev);
      } else {
        assert.deepEqual([n.rev, n.body], [c.rev, c.body], c.title);
      }
    }
    const m2 = await publish("bytes");
    assert.equal(m2, m1.replace("end of crlf card", "end of crlf card more"));
  });

  await step(L("split with the cursor at 0 writes at=0, never a stale offset"), async () => {
    const before = cardOf(await draft("splitme"), "Part");
    await openEditor(page, "splitme", before.id);
    await page.locator("form.ce input[name=at]").fill("5");
    await page.locator("form.ce input[name=split_title]").fill("Never");
    await setCursor(page, 0);
    let posted = false;
    const seen = (r) => { if (r.method() === "POST") posted = true; };
    page.on("request", seen);
    await page.locator("form.ce .ce-split").click();
    await page.waitForTimeout(500);
    page.off("request", seen);
    assert.equal(await page.locator("form.ce input[name=at]").inputValue(), "0");
    assert.equal(posted, false, "min=1 stops the form before it is sent");
    const after = cardOf(await draft("splitme"), "Part");
    assert.deepEqual([after.rev, after.body], [before.rev, before.body]);
  });

  await step(L("split at the editor's cursor after CRLF and an emoji"), async () => {
    const d = await draft("splitme");
    const part = cardOf(d, "Part");
    await openEditor(page, "splitme", part.id);
    const text = await value(page);
    assert.equal(text, "a\u{1F600}b\r\nfirstsecond");
    await setCursor(page, text.indexOf("second"));
    await page.locator("form.ce input[name=split_title]").fill("Second part");
    await Promise.all([page.waitForNavigation(), page.locator("form.ce .ce-split").click()]);
    const after = await draft("splitme");
    assert.equal(cardOf(after, "Part").body, "a\u{1F600}b\r\nfirst");
    assert.equal(cardOf(after, "Second part").body, "second");
  });

  await step(L("the graph page draws one node per skill and a double click opens one"), async () => {
    await page.goto(base + "/graph");
    const all = await api("GET", "/skills?drafts=1");
    await page.locator("#gstat").filter({ hasText: /skills/ }).waitFor({ timeout: 10000 });
    assert.match(await page.locator("#gstat").textContent(), new RegExp("^" + all.length + " skills"));
    // A click focuses the node and may pan it clear of the details panel, so
    // click once, let the view settle, then double click where it ends up.
    const where = () => page.evaluate(() => {
      const box = document.getElementById("graph"), cy = box._cyreg.cy;
      const p = cy.getElementById("foo-bar").renderedPosition(), r = box.getBoundingClientRect();
      return { x: r.left + p.x, y: r.top + p.y };
    });
    const settle = async () => {
      let last = "";
      for (let i = 0; i < 50; i++) {
        const now = JSON.stringify(await where());
        if (now === last) return JSON.parse(now);
        last = now;
        await page.waitForTimeout(300);
      }
      throw new Error("the graph does not settle");
    };
    assert.equal(await page.evaluate(() => document.getElementById("graph")._cyreg.cy.nodes().length), all.length);
    let pt = await settle();
    await page.mouse.click(pt.x, pt.y);
    await page.locator("#ginfo").waitFor({ timeout: 5000 });
    pt = await settle();
    await Promise.all([page.waitForURL(/\/skills\/foo-bar$/, { timeout: 10000 }), page.mouse.dblclick(pt.x, pt.y)]);
  });

  await step(L("zero CSP violations and console errors on the graph page"), async () => {
    await page.goto(base + "/graph");
    await page.locator("#gstat").filter({ hasText: /skills/ }).waitFor({ timeout: 10000 });
    await clean(page, errors, "graph page");
  });

  await step(L("the graph goes fullscreen and Escape leaves it"), async () => {
    await page.goto(base + "/graph");
    await page.locator("#gstat").filter({ hasText: /skills/ }).waitFor({ timeout: 10000 });
    const btn = page.getByRole("button", { name: "Fullscreen" });
    await btn.click();
    assert.equal(await btn.getAttribute("aria-pressed"), "true");
    assert.ok(await page.locator("#gwrap.is-full").count());
    const vp = page.viewportSize();
    const r = await page.locator("#graph").boundingBox();
    assert.ok(r.width >= vp.width - 1 && r.height >= vp.height * 0.7, "graph fills the overlay: " + JSON.stringify(r));
    await page.keyboard.press("Escape");
    assert.equal(await btn.getAttribute("aria-pressed"), "false");
  });

  await ctx.close();

  // Scripts off: the text area is the editor and a save keeps the bytes.
  const off = await browser.newContext({ javaScriptEnabled: false });
  const p2 = await off.newPage();
  await step(L("scripts off: the text area works and saves"), async () => {
    const before = await draft("bytes");
    const c = cardOf(before, "CRLF card");
    await p2.goto(editURL("bytes", c.id));
    assert.equal(await p2.locator(".ed-host").count(), 0);
    const ta = p2.locator("textarea[data-editor]");
    assert.ok(await ta.isVisible());
    let form = await save(p2);
    assert.equal(form.get("body_json"), null);
    let after = await draft("bytes");
    assert.equal(after.draft_rev, before.draft_rev, "no change without an edit");
    await p2.goto(editURL("bytes", c.id));
    await ta.fill((await ta.inputValue()) + " nojs");
    form = await save(p2);
    after = await draft("bytes");
    assert.equal(cardOf(after, "CRLF card").body, c.body + " nojs");
  });
  await off.close();
  await runImport(browser);
  await runSession(browser);
  await runDensity(browser);
  await browser.close();
}

let failed = true;
try {
  await ready();
  await seed();
  await run();
  failed = results.some((r) => r[0] === "FAIL");
} finally {
  stop();
}
for (const r of results) console.log(r.join(" | "));
const count = (k) => results.filter((r) => r[0] === k).length;
console.log(`${count("PASS")} passed, ${count("FAIL")} failed, ${count("SKIP")} skipped (${which})`);
process.exit(failed ? 1 : 0);
