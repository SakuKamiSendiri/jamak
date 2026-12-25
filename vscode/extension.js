// Ekstensi VS Code untuk Jamak. Semua pemeriksaan dilakukan `jmk check --json`,
// jadi pesannya selalu sama dengan yang muncul di terminal.
const vscode = require("vscode");
const { execFile } = require("child_process");
const path = require("path");

const DELAY = 300; // jeda setelah mengetik, dalam milidetik
let diagnostics; // garis merah
let found; // { jmk, python }, dicari sekali
let warned = false;
const owned = new Map(); // dokumen -> file yang garis merahnya berasal dari dokumen itu
const timers = new Map();
const hints = new Map(); // dokumen -> { version, names }
const runs = new Map(); // dokumen -> proses jmk yang sedang berjalan

function exec(command, args, options = {}, input) {
  return new Promise((resolve) => {
    const child = execFile(command, args, { windowsHide: true, maxBuffer: 1 << 26, ...options }, (error, stdout, stderr) =>
      resolve({ error, stdout, stderr })
    );
    child.stdin.on("error", () => {}); // programnya bisa berhenti sebelum membaca semuanya
    child.stdin.end(input || "");
    if (options.started) options.started(child);
  });
}

const setting = (name) => vscode.workspace.getConfiguration("jamak").get(name) || "";

// Mencari jmk: dari pengaturan, lalu paket pip, lalu PATH. Yang dari pip langsung diketahui Python-nya.
async function locate() {
  const python = setting("python");
  if (setting("path")) return { jmk: setting("path"), python };
  const names = python ? [python] : process.platform === "win32" ? ["python", "py"] : ["python3", "python"];
  for (const name of names) {
    const { error, stdout } = await exec(name, ["-c", "import sys, jamak; print(jamak.JMK); print(sys.executable)"], { timeout: 15000 });
    const [jmk, executable] = stdout.split(/\r?\n/);
    if (!error && jmk) return { jmk, python: executable };
  }
  // jmk tanpa perintah menampilkan cara pakai dan berhenti dengan kode 2.
  const { error, stderr } = await exec("jmk", [], { timeout: 15000 });
  return error && error.code === "ENOENT" ? null : stderr.includes("Jamak") ? { jmk: "jmk", python } : null;
}

async function tool() {
  if (!found) found = locate();
  const result = await found;
  if (!result) {
    found = undefined;
    if (!warned) {
      warned = true;
      vscode.window.showErrorMessage("Jamak belum ditemukan. Pasang dengan `pip install` file .whl-nya, atau isi letak jmk di pengaturan.", "Buka Pengaturan").then((choice) => {
        if (choice) vscode.commands.executeCommand("workbench.action.openSettings", "jamak.path");
      });
    }
  }
  return result;
}

const environment = (python) => (python ? { ...process.env, JMK_PYTHON: python } : process.env);

// jmk menghitung kolom per karakter, sedangkan VS Code per satuan UTF-16 (emoji dihitung dua).
function column(text, characters) {
  let at = 0;
  for (const c of text) {
    if (characters-- <= 0) return at;
    at += c.length;
  }
  return at + Math.max(0, characters);
}

function toRange(lines, item) {
  const line = Math.max(0, item.line - 1);
  const text = lines[line] || "";
  const from = column(text, item.col - 1);
  return new vscode.Range(line, from, line, Math.max(from + 1, column(text, item.col - 1 + item.len)));
}

async function check(document) {
  const key = document.uri.toString();
  if (document.languageId !== "jamak" || document.isClosed || !vscode.workspace.isTrusted) return;
  const jmk = await tool();
  if (!jmk || document.isClosed) return;
  const version = document.version;
  const text = document.getText();
  const saved = document.uri.scheme === "file";
  const name = saved ? document.uri.fsPath : "untitled.jmk";
  if (runs.has(key)) runs.get(key).kill();
  const { stdout, stderr } = await exec(jmk.jmk, ["check", "--json", name], {
    cwd: saved ? path.dirname(name) : undefined,
    started: (child) => runs.set(key, child),
  }, text);
  if (document.isClosed || document.version !== version) return; // hasil untuk teks yang lama
  runs.delete(key);
  let report;
  try {
    report = JSON.parse(stdout);
  } catch {
    if (stderr.includes("not a .jmk file") && !warned) {
      warned = true;
      vscode.window.showWarningMessage("Versi Jamak yang terpasang belum mendukung VS Code. Pasang versi 0.10.0 atau lebih baru.");
    }
    return;
  }
  const files = new Map([[key, { uri: document.uri, list: [] }]]);
  for (const e of report.errors) {
    const own = !saved || path.relative(e.file, name) === "";
    const uri = own ? document.uri : vscode.Uri.file(e.file);
    let lines;
    if (own) lines = text.split(/\r?\n/);
    else {
      try {
        lines = Buffer.from(await vscode.workspace.fs.readFile(uri)).toString("utf8").split(/\r?\n/);
      } catch {
        lines = [];
      }
    }
    const d = new vscode.Diagnostic(toRange(lines, e), e.message + (e.help ? "\n\u2192 " + e.help : ""), vscode.DiagnosticSeverity.Error);
    d.source = "jamak";
    if (e.message.endsWith("is never used") || e.message.includes("is imported but never used")) d.tags = [vscode.DiagnosticTag.Unnecessary];
    const id = uri.toString();
    if (!files.has(id)) files.set(id, { uri, list: [] });
    files.get(id).list.push(d);
  }
  if (document.isClosed || document.version !== version) return;
  for (const uri of owned.get(key) || []) {
    if (!files.has(uri.toString())) diagnostics.delete(uri);
  }
  for (const { uri, list } of files.values()) diagnostics.set(uri, list);
  owned.set(key, [...files.values()].map((f) => f.uri));
  hints.set(key, { version, names: report.names });
}

function later(document, delay) {
  const key = document.uri.toString();
  clearTimeout(timers.get(key));
  timers.set(key, setTimeout(() => check(document), delay));
}

function forget(document) {
  const key = document.uri.toString();
  clearTimeout(timers.get(key));
  for (const uri of owned.get(key) || []) diagnostics.delete(uri);
  for (const map of [timers, owned, hints, runs]) map.delete(key);
}

function hover(document, position) {
  const saved = hints.get(document.uri.toString());
  if (!saved || saved.version !== document.version) return;
  const text = document.lineAt(position.line).text;
  for (const item of saved.names) {
    if (item.line !== position.line + 1) continue;
    const range = toRange({ [position.line]: text }, item);
    if (range.contains(position)) return new vscode.Hover(new vscode.MarkdownString().appendCodeblock(item.text, "jamak"), range);
  }
}

// Merapikan isi editor. Jika kodenya masih salah tulis, tidak ada yang diubah.
async function format(document) {
  if (!vscode.workspace.isTrusted) return [];
  const jmk = await tool();
  if (!jmk) return [];
  const text = document.getText();
  const { error, stdout } = await exec(jmk.jmk, ["fmt", "-"], {}, text);
  if (error || stdout === text) return [];
  return [vscode.TextEdit.replace(new vscode.Range(document.positionAt(0), document.positionAt(text.length)), stdout)];
}

// Dijalankan sebagai task, supaya nama folder yang berisi spasi aman di semua terminal.
async function start(command) {
  const editor = vscode.window.activeTextEditor;
  if (!editor || editor.document.languageId !== "jamak") return;
  if (!vscode.workspace.isTrusted) {
    vscode.window.showErrorMessage("Percayai folder ini dulu sebelum menjalankan kodenya.");
    return;
  }
  const document = editor.document;
  if (document.isUntitled) {
    vscode.window.showErrorMessage("Simpan filenya dulu dengan akhiran .jmk.");
    return;
  }
  if (!(await document.save())) return;
  const jmk = await tool();
  if (!jmk) return;
  const file = document.uri.fsPath;
  const process = new vscode.ProcessExecution(jmk.jmk, [command, file], { cwd: path.dirname(file), env: jmk.python ? { JMK_PYTHON: jmk.python } : undefined });
  const task = new vscode.Task({ type: "jamak", command }, vscode.TaskScope.Workspace, path.basename(file), "jamak", process, []);
  task.presentationOptions = { reveal: vscode.TaskRevealKind.Always, panel: vscode.TaskPanelKind.Dedicated, clear: true, echo: false, focus: command === "run" };
  await vscode.tasks.executeTask(task);
}

function activate(context) {
  diagnostics = vscode.languages.createDiagnosticCollection("jamak");
  const all = (delay) => vscode.workspace.textDocuments.forEach((d) => later(d, delay));
  context.subscriptions.push(
    diagnostics,
    vscode.workspace.onDidOpenTextDocument((d) => later(d, 0)),
    vscode.workspace.onDidChangeTextDocument((e) => e.contentChanges.length > 0 && later(e.document, DELAY)),
    vscode.workspace.onDidSaveTextDocument((d) => d.languageId === "jamak" && all(0)), // file lain bisa meng-import file ini
    vscode.workspace.onDidCloseTextDocument(forget),
    vscode.workspace.onDidGrantWorkspaceTrust(() => all(0)),
    vscode.workspace.onDidChangeConfiguration((e) => {
      if (!e.affectsConfiguration("jamak")) return;
      found = undefined;
      warned = false;
      all(0);
    }),
    vscode.languages.registerHoverProvider("jamak", { provideHover: hover }),
    vscode.languages.registerDocumentFormattingEditProvider("jamak", { provideDocumentFormattingEdits: format }),
    vscode.commands.registerCommand("jamak.test", () => start("test")),
    vscode.commands.registerCommand("jamak.run", () => start("run")),
    vscode.commands.registerCommand("jamak.build", () => start("build"))
  );
  all(0);
}

module.exports = { activate, deactivate() {} };
