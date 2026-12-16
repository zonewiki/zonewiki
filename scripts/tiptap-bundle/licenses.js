// Prints the name, version and license text of each package in the bundle
// (those esbuild's metafile, argv[2], took a file from); run by build.sh.
const fs = require('fs');
const meta = JSON.parse(fs.readFileSync(process.argv[2], 'utf8'));
const dirs = new Set();
for (const input of Object.keys(meta.inputs)) {
  const m = input.match(/^node_modules\/((?:@[^/]+\/)?[^/]+)\//);
  if (m) dirs.add(`node_modules/${m[1]}`);
}
if (dirs.size === 0) throw new Error('no package in the metafile');
for (const p of [...dirs].sort()) {
  const pkg = JSON.parse(fs.readFileSync(`${p}/package.json`, 'utf8'));
  const lic = fs.readdirSync(p).find(f => /^licen[cs]e/i.test(f));
  console.log(`== ${pkg.name} ${pkg.version} (${pkg.license})`);
  console.log(lic ? fs.readFileSync(`${p}/${lic}`, 'utf8') : '(no license file in the package)');
}
