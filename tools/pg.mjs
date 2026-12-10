// Yerel geliştirme veritabanları (PGlite = WASM PostgreSQL, TCP soketi ile). Üretimde gerçek PostgreSQL kullanılır.
// Kullanım: node tools/pg.mjs start   (ön planda çalışır; Ctrl+C ile durdurulur)
//   pgw_api -> postgres://postgres:postgres@127.0.0.1:54329/postgres
//   pgw_sso -> postgres://postgres:postgres@127.0.0.1:54330/postgres
import { PGlite } from "@electric-sql/pglite";
import { PGLiteSocketServer } from "@electric-sql/pglite-socket";
import { mkdirSync } from "node:fs";
import { resolve, dirname } from "node:path";
import { fileURLToPath } from "node:url";

const root = resolve(dirname(fileURLToPath(import.meta.url)), "..");
const INSTANCES = [
  { name: "api", port: Number(process.env.PGW_API_DB_PORT || 54329) },
  { name: "sso", port: Number(process.env.PGW_SSO_DB_PORT || 54330) },
];

if ((process.argv[2] || "start") !== "start") {
  console.log("Durdurmak için `start` çalıştıran süreci Ctrl+C ile sonlandırın.");
  process.exit(0);
}

mkdirSync(resolve(root, ".data"), { recursive: true });
const running = [];
for (const inst of INSTANCES) {
  const db = await PGlite.create({ dataDir: resolve(root, ".data", `pg-${inst.name}`) });
  // Go servislerinin bağlantı havuzları birden çok bağlantı açar; pglite-socket varsayılanı (1) yetmez.
  const maxConnections = Number(process.env.PGW_DEV_DB_MAX_CONNS || 100);
  const server = new PGLiteSocketServer({ db, port: inst.port, host: "127.0.0.1", maxConnections });
  await server.start();
  running.push({ db, server });
  console.log(`[${inst.name}] hazır: postgres://postgres:postgres@127.0.0.1:${inst.port}/postgres`);
}

const stop = async () => {
  console.log("veritabanları durduruluyor...");
  for (const r of running) {
    try { await r.server.stop(); await r.db.close(); } catch {}
  }
  process.exit(0);
};
process.on("SIGINT", stop);
process.on("SIGTERM", stop);
setInterval(() => {}, 1 << 30);
