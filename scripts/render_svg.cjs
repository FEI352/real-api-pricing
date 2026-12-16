// SVG 是源文件，PNG 仅为等比例预览。需要 npm 包 sharp。
const fs = require('node:fs');
const path = require('node:path');
const sharp = require('sharp');
const out = path.resolve(__dirname, '../_build');
let stems;
const manifest = path.join(out, 'render-manifest.json');
if (fs.existsSync(manifest)) {
  stems = JSON.parse(fs.readFileSync(manifest, 'utf8')).map((s) => (typeof s === 'string' ? s : s.stem));
} else {
  stems = JSON.parse(fs.readFileSync(path.join(out, 'SVG坐标核对.json'), 'utf8')).map(({ stem }) => stem);
}
async function main() {
  for (const stem of stems) {
    const svg = path.join(out, stem + '.svg');
    if (!fs.existsSync(svg)) continue;
    await sharp(svg, { density: 144 })
      .png().toFile(path.join(out, stem + '.png'));
    console.log(stem + '.png');
  }
}
main().catch(error => { console.error(error); process.exitCode = 1; });
