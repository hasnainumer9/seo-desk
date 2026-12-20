// Builds SEO-Desk.exe with its icon and version details. Needs Go and Node.
// Run from the tools folder: npm install, then node build.mjs
import * as R from 'resedit';
import fs from 'node:fs';
import path from 'node:path';
import { execFileSync } from 'node:child_process';
import { fileURLToPath } from 'node:url';

const here = path.dirname(fileURLToPath(import.meta.url)), root = path.join(here, '..');
const out = path.join(root, 'SEO-Desk.exe');
const [major, minor, patch = 0] = fs.readFileSync(path.join(root, 'main.go'), 'utf8').match(/const version = "([\d.]+)"/)[1].split('.').map(Number);

execFileSync('go', ['build', '-trimpath', '-ldflags', '-s -w -H windowsgui', '-o', out, '.'],
  { cwd: root, stdio: 'inherit', env: { ...process.env, GOOS: 'windows', GOARCH: 'amd64' } });

const exe = R.NtExecutable.from(fs.readFileSync(out)), res = R.NtExecutableResource.from(exe);
const icon = R.Data.IconFile.from(fs.readFileSync(path.join(here, 'icon.ico')));
R.Resource.IconGroupEntry.replaceIconsForResource(res.entries, 1, 1033, icon.icons.map(i => i.data));
const v = R.Resource.VersionInfo.createEmpty();
v.setFileVersion(major, minor, patch, 0, 1033);
v.setProductVersion(major, minor, patch, 0, 1033);
v.setStringValues({ lang: 1033, codepage: 1200 }, { ProductName: 'MetaTag SEO Desk', FileDescription: 'MetaTag SEO Desk', CompanyName: 'MetaTag Studio' });
v.outputToResourceEntries(res.entries);
res.outputResource(exe);
fs.writeFileSync(out, Buffer.from(exe.generate()));
console.log(`Built SEO-Desk.exe ${major}.${minor}.${patch}`);
