// Site ve panel için favicon üretir: node tools/build-icons.mjs
// Çıktı: apps/{site,console}/src/app/{icon.svg,favicon.ico,apple-icon.png} (Next.js bunları otomatik bağlar).
import sharp from "sharp";
import { writeFileSync } from "node:fs";

const INK = "#1c1b17", BG = "#f4f2ec";
// Logo işareti (header.tsx ile aynı çizim), küçük boyutta okunsun diye kenara taşan kare ve biraz kalın çizgi.
const mark = (fg, bg, stroke = 2.1) => `<rect width="24" height="24" rx="5" fill="${fg}"/>
  <path d="M5 7h6.5a3 3 0 0 1 3 3v0a3 3 0 0 0 3 3H19M5 17h6.5a3 3 0 0 0 3-3" fill="none" stroke="${bg}" stroke-width="${stroke}" stroke-linecap="round"/>
  <circle cx="19" cy="13" r="1.8" fill="${bg}"/>`;

// SVG: koyu temalı sekmelerde renkler tersine döner.
const svg = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24">
<style>.f{fill:${INK}}.s{stroke:${BG}}.d{fill:${BG}}@media (prefers-color-scheme:dark){.f{fill:${BG}}.s{stroke:${INK}}.d{fill:${INK}}}</style>
<rect class="f" width="24" height="24" rx="5"/>
<path class="s" d="M5 7h6.5a3 3 0 0 1 3 3v0a3 3 0 0 0 3 3H19M5 17h6.5a3 3 0 0 0 3-3" fill="none" stroke-width="2.1" stroke-linecap="round"/>
<circle class="d" cx="19" cy="13" r="1.8"/>
</svg>
`;
const flat = (size, pad = 0) => {
  const s = 24 + pad * 2;
  return Buffer.from(`<svg xmlns="http://www.w3.org/2000/svg" width="${size}" height="${size}" viewBox="${-pad} ${-pad} ${s} ${s}">${pad ? `<rect x="${-pad}" y="${-pad}" width="${s}" height="${s}" fill="${INK}"/>` : ""}${mark(INK, BG)}</svg>`);
};
const png = (size, pad) => sharp(flat(size, pad)).png().toBuffer();

// ICO: PNG gömülü çok boyutlu (16, 32, 48).
async function ico(sizes) {
  const imgs = await Promise.all(sizes.map((s) => png(s)));
  const head = Buffer.alloc(6 + 16 * sizes.length);
  head.writeUInt16LE(0, 0); head.writeUInt16LE(1, 2); head.writeUInt16LE(sizes.length, 4);
  let off = head.length;
  sizes.forEach((s, i) => {
    const e = 6 + 16 * i;
    head.writeUInt8(s >= 256 ? 0 : s, e); head.writeUInt8(s >= 256 ? 0 : s, e + 1);
    head.writeUInt16LE(1, e + 4); head.writeUInt16LE(32, e + 6);
    head.writeUInt32LE(imgs[i].length, e + 8); head.writeUInt32LE(off, e + 12);
    off += imgs[i].length;
  });
  return Buffer.concat([head, ...imgs]);
}

const favicon = await ico([16, 32, 48]);
const apple = await png(180, 3); // iOS köşeleri kendisi yuvarlar: tam dolu kare, kenar boşluklu işaret
for (const app of ["site", "console"]) {
  const dir = `apps/${app}/src/app`;
  writeFileSync(`${dir}/icon.svg`, svg);
  writeFileSync(`${dir}/favicon.ico`, favicon);
  writeFileSync(`${dir}/apple-icon.png`, apple);
}
console.log("favicon.ico", favicon.length, "bayt; apple-icon.png", apple.length, "bayt");
