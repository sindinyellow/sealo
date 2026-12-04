import { existsSync, rmSync } from 'node:fs';
import { execFileSync } from 'node:child_process';
import { tmpdir } from 'node:os';
import { dirname, join, resolve } from 'node:path';
import { fileURLToPath, pathToFileURL } from 'node:url';

const __filename = fileURLToPath(import.meta.url);
const __dirname = dirname(__filename);
const webDir = resolve(__dirname, '..');

async function loadEsbuild() {
  const candidates = [
    join(webDir, 'node_modules', '.pnpm', 'node_modules', 'esbuild', 'lib', 'main.js'),
    join(webDir, 'node_modules', 'esbuild', 'lib', 'main.js'),
  ];
  for (const p of candidates) {
    if (existsSync(p)) {
      return await import(pathToFileURL(p).href);
    }
  }
  throw new Error(`esbuild not found under ${webDir}/node_modules`);
}

const esbuild = await loadEsbuild();
const outFile = join(tmpdir(), `sealo-ui-regression-${process.pid}-${Date.now()}.cjs`);

try {
  await esbuild.build({
    entryPoints: [join(__dirname, 'inbox_regression.test.tsx')],
    bundle: true,
    platform: 'node',
    format: 'cjs',
    outfile: outFile,
    logLevel: 'silent',
    jsx: 'automatic',
  });
  execFileSync(process.execPath, [outFile], { stdio: 'inherit' });
} finally {
  if (existsSync(outFile)) {
    rmSync(outFile, { force: true });
  }
}
