#!/usr/bin/env node
'use strict';

const fs = require('fs');
const os = require('os');
const path = require('path');
const childProcess = require('child_process');

const FIXED_COMMIT = 'db2bea4c84e7b14a73b8af9ab91f8500e4ac2d0b';
const REDACTION_RULES = [
  'All sample node server, SNI, Host, address, and URL values must be example.com/example.net/example.org/example.invalid names.',
  'IPv4 and IPv6 literals are forbidden in samples, including private and loopback addresses.',
  'Credentials are synthetic placeholders only; never use a real password, UUID, token, or subscription.',
  'The generated V2rayN file is standard Base64 of the original URI producer output and contains no live endpoint.',
];

function fail(message) {
  throw new Error(message);
}

function run(command, args, options = {}) {
  const result = childProcess.spawnSync(command, args, {
    encoding: 'utf8',
    stdio: ['ignore', 'pipe', 'pipe'],
    ...options,
  });
  if (result.error) fail(`${command} failed: ${result.error.message}`);
  if (result.status !== 0) {
    fail(`${command} ${args.join(' ')} failed: ${(result.stderr || result.stdout || '').trim()}`);
  }
  return (result.stdout || '').trim();
}

function readJSON(file) {
  try {
    return JSON.parse(fs.readFileSync(file, 'utf8'));
  } catch (error) {
    fail(`invalid JSON ${file}: ${error.message}`);
  }
}

function walkStrings(value, visit, key = '') {
  if (typeof value === 'string') return visit(value, key);
  if (Array.isArray(value)) return value.forEach((item) => walkStrings(item, visit, key));
  if (value && typeof value === 'object') {
    return Object.entries(value).forEach(([childKey, childValue]) => walkStrings(childValue, visit, childKey));
  }
}

function validateSample(sample, sampleFile) {
  if (!sample || typeof sample !== 'object' || !Array.isArray(sample.nodes) || sample.nodes.length < 2) {
    fail(`sample ${sampleFile} must define at least two nodes`);
  }
  if (!sample.id || !sample.version) fail(`sample ${sampleFile} requires id and version`);
  const allowedProtocols = new Set(['ss', 'vmess', 'vless', 'trojan', 'hysteria2', 'tuic', 'socks5', 'http']);
  const domainPattern = /(?:^|[^a-z0-9.-])([a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?(?:\.[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?)+)(?=$|[^a-z0-9.-])/ig;
  const allowedDomain = (domain) => domain === 'example.com' || domain === 'example.net' || domain === 'example.org' || domain === 'example.invalid' || /\.(?:example\.com|example\.net|example\.org|example\.invalid)$/.test(domain);
  walkStrings(sample, (value, key) => {
    if (/\b(?:\d{1,3}\.){3}\d{1,3}\b/.test(value) || value.includes('[') && value.includes(']')) {
      fail(`sample ${sampleFile} contains a forbidden IP literal in ${key}`);
    }
    if (['server', 'sni', 'host', 'address', 'url'].includes(key)) {
      for (const match of value.matchAll(domainPattern)) {
        if (!allowedDomain(match[1].toLowerCase())) fail(`sample ${sampleFile} contains a non-fictional domain ${match[1]} in ${key}`);
      }
    }
  });
  for (const [index, node] of sample.nodes.entries()) {
    if (!node.name || !allowedProtocols.has(node.type) || !node.server || !Number.isInteger(node.port)) {
      fail(`sample node ${index} is missing name/type/server/port or uses an unsupported protocol`);
    }
  }
}

function writeJSON(file, value) {
  fs.writeFileSync(file, `${JSON.stringify(value, null, 2)}\n`, { mode: 0o644 });
}

function main() {
  const repo = path.resolve(__dirname, '../..');
  const reference = process.env.SUBFORGE_REFERENCE || '/data/reference/backend/backend';
  const deps = process.env.SUBFORGE_GOLDEN_NODE_PATH || '/tmp/subforge-golden-deps/node_modules';
  const sampleFile = process.env.SUBFORGE_GOLDEN_SAMPLE || path.join(repo, 'testdata/golden/minimal-v1/sample.json');
  const outputDir = process.env.SUBFORGE_GOLDEN_OUTPUT || path.join(repo, 'testdata/golden/minimal-v1');

  if (!fs.existsSync(reference)) fail(`reference backend does not exist: ${reference}`);
  const actualCommit = run('git', ['-C', reference, 'rev-parse', 'HEAD']);
  if (actualCommit !== FIXED_COMMIT) fail(`reference backend HEAD ${actualCommit} does not match fixed commit ${FIXED_COMMIT}; no files were written`);
  if (!fs.existsSync(deps)) fail(`Node dependencies not found at ${deps}; install them outside the reference repository`);

  const sample = readJSON(sampleFile);
  validateSample(sample, sampleFile);

  const driver = path.join(os.tmpdir(), `subforge-golden-driver-${process.pid}.js`);
  const driverSource = `
    process.chdir(${JSON.stringify(reference)});
    require('@babel/register')({ extensions: ['.js'], configFile: ${JSON.stringify(path.join(reference, '.babelrc'))} });
    const { ProxyUtils } = require(${JSON.stringify(path.join(reference, 'src/core/proxy-utils/index.js'))});
    const input = JSON.parse(process.argv[2]);
    const options = {};
    const clash = ProxyUtils.produce(input.nodes, 'Clash', 'external', options);
    const uri = ProxyUtils.produce(input.nodes, 'URI', 'external', options);
    process.stdout.write(JSON.stringify({ clash, uri }));
  `;
  fs.writeFileSync(driver, driverSource, { mode: 0o600 });
  let generated;
  try {
    generated = JSON.parse(run('node', [driver, JSON.stringify(sample)], { env: { ...process.env, NODE_PATH: deps } }));
  } finally {
    try { fs.unlinkSync(driver); } catch (_) {}
  }
  if (!generated.clash || !generated.uri) fail('reference producer returned incomplete output');

  const generatedAt = new Date().toISOString();
  const v2rayn = Buffer.from(generated.uri, 'utf8').toString('base64');
  const metadata = (file, producer, parameters) => ({
    schema_version: 1,
    reference_backend_commit: FIXED_COMMIT,
    input_sample: { id: sample.id, version: String(sample.version), file: path.basename(sampleFile) },
    producer: { name: producer, parameters },
    redaction_rules: REDACTION_RULES,
    generated_at_utc: generatedAt,
    golden_file: file,
  });

  const staging = fs.mkdtempSync(path.join(os.tmpdir(), 'subforge-golden-staging-'));
  try {
    fs.writeFileSync(path.join(staging, 'clash.yaml'), generated.clash, 'utf8');
    writeJSON(path.join(staging, 'clash.yaml.json'), metadata('clash.yaml', 'Clash', { type: 'external', options: {} }));
    fs.writeFileSync(path.join(staging, 'v2rayn.txt'), `${v2rayn}\n`, 'utf8');
    writeJSON(path.join(staging, 'v2rayn.txt.json'), metadata('v2rayn.txt', 'URI (V2rayN)', { type: 'external', options: {}, encoding: 'base64' }));
    for (const file of ['clash.yaml', 'clash.yaml.json', 'v2rayn.txt', 'v2rayn.txt.json']) {
      if (fs.statSync(path.join(staging, file)).size === 0) fail(`generated file is empty: ${file}`);
    }
    fs.mkdirSync(outputDir, { recursive: true });
    for (const file of ['clash.yaml', 'clash.yaml.json', 'v2rayn.txt', 'v2rayn.txt.json']) {
      fs.renameSync(path.join(staging, file), path.join(outputDir, file));
    }
  } finally {
    try { fs.rmdirSync(staging); } catch (_) {}
  }
  process.stdout.write(`generated ${path.relative(repo, outputDir)} from ${FIXED_COMMIT}\n`);
}

try { main(); } catch (error) { process.stderr.write(`golden generation failed: ${error.message}\n`); process.exitCode = 1; }
