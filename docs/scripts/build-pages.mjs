// Temporary bridge for existing bookmarks. Deploy manually once Community is live.
import { mkdirSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { join } from 'node:path';
import { fileURLToPath } from 'node:url';

const docs = fileURLToPath(new URL('../', import.meta.url));
const output = join(docs, '../dist/docs-pages');
const site = 'https://docs.whodb.com/community';
const sitemap = readFileSync(join(docs, 'dist/sitemap.xml'), 'utf8');
const routes = new Set(['/']);
for (const [, href] of sitemap.matchAll(/<loc>([^<]+)<\/loc>/g)) {
  const path = new URL(href).pathname;
  if (!/^\/[a-z0-9_-]+(?:\/[a-z0-9_-]+)*$/i.test(path)) throw new Error('Unexpected Community path ' + path);
  routes.add(path);
}
if (!routes.has('/introduction') || !routes.has('/installation')) throw new Error('Incomplete Community sitemap');
rmSync(output, { recursive: true, force: true });
routes.add('/resources/enterprise-edition');
for (const route of routes) {
  const target = site + (route === '/resources/enterprise-edition' ? '/guides/move-to-platform' : route);
  const directory = join(output, route);
  mkdirSync(directory, { recursive: true });
  writeFileSync(join(directory, 'index.html'), `<!doctype html>
<html lang="en"><head><meta charset="utf-8">
<title>WhoDB Community documentation has moved</title>
<link rel="canonical" href="${target}">
<script>location.replace(${JSON.stringify(target)} + location.search + location.hash)</script>
<meta http-equiv="refresh" content="0;url=${target}">
</head><body><a href="${target}">Open the WhoDB Community documentation</a></body></html>
`);
}
writeFileSync(join(output, '.nojekyll'), '');
writeFileSync(join(output, '404.html'), `<!doctype html><html lang="en"><title>Documentation page not found</title>
<a href="${site}/">Browse the WhoDB Community manual</a></html>`);
console.log(`Built ${routes.size} redirect pages in ${output}`);
