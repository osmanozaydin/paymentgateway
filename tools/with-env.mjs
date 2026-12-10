// Yerel geliştirme: kökteki .env.local dosyasını yükleyip verilen komutu çalıştırır.
// Kullanım: node tools/with-env.mjs [--db api|sso] <komut> [argümanlar...]
//   --db api|sso  DATABASE_URL'i .env.local'deki API_DATABASE_URL / SSO_DATABASE_URL'den atar.
import { spawn } from "node:child_process";
import { existsSync, readFileSync } from "node:fs";
import { resolve, dirname } from "node:path";
import { fileURLToPath } from "node:url";

const root = resolve(dirname(fileURLToPath(import.meta.url)), "..");
const file = resolve(root, ".env.local");
const env = { ...process.env };

if (existsSync(file)) {
  for (const line of readFileSync(file, "utf8").split(/\r?\n/)) {
    const m = line.match(/^\s*([A-Za-z_][A-Za-z0-9_]*)\s*=\s*(.*)\s*$/);
    if (m && !(m[1] in process.env)) env[m[1]] = m[2].replace(/^(['"])(.*)\1$/, "$2");
  }
} else {
  console.warn("uyarı: .env.local bulunamadı; varsayılanlarla çalışılıyor");
}

let args = process.argv.slice(2);
if (args[0] === "--db") {
  const key = `${args[1].toUpperCase()}_DATABASE_URL`;
  if (!env[key]) throw new Error(`${key} .env.local içinde tanımlı değil`);
  env.DATABASE_URL = env[key];
  args = args.slice(2);
}
if (args.length === 0) {
  console.error("kullanım: node tools/with-env.mjs [--db api|sso] <komut> [argümanlar...]");
  process.exit(2);
}

// Göreli yol verilen çalıştırılabilir dosyalar (ör. .tools/pgw-sso.exe) Windows kabuğunda da bulunsun diye mutlak yola çevrilir.
if (existsSync(resolve(root, args[0]))) args[0] = `"${resolve(root, args[0])}"`;

const child = spawn(args[0], args.slice(1), { cwd: root, env, stdio: "inherit", shell: process.platform === "win32" });
for (const sig of ["SIGINT", "SIGTERM"]) process.on(sig, () => child.kill(sig));
child.on("exit", (code, signal) => process.exit(signal ? 1 : (code ?? 0)));
