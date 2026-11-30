const fs = require('fs');
const path = require('path');
const { spawn, execFileSync } = require('child_process');

const label = process.env.OPS_UI_LABEL || 'final';
const worktree = process.env.OPS_UI_ROOT || 'D:/Codes/DevOpsTool/.cache/core-sql-import-reliability/worktree';
const artifacts = 'D:/Codes/DevOpsTool/.cache/core-sql-import-reliability/worktree/artifacts/core-sql-import-reliability/ui';
const outputPath = path.join(artifacts, label + '-ui-all-partitioned.jsonl');
const summaryPath = path.join(artifacts, label + '-ui-all-partitioned-summary.json');
const env = {
  ...process.env,
  GOTOOLCHAIN: 'local',
  GOCACHE: 'C:/Users/admin/AppData/Local/go-build',
  GOPATH: 'C:/Users/admin/go',
  LocalAppData: 'C:/Users/admin/AppData/Local',
  APPDATA: 'C:/Users/admin/AppData/Roaming',
};
const knownHangs = new Set(JSON.parse(fs.readFileSync(path.join(artifacts, 'known-hangs.json'), 'utf8')).hangs);

function parseLines(text) {
  const events = [];
  for (const line of text.split(/\r?\n/)) {
    if (!line.trim()) continue;
    try {
      events.push(JSON.parse(line));
    } catch {}
  }
  return events;
}

function terminalNames(events) {
  return new Set(events.filter((event) => event.Test && !event.Test.includes('/') && ['pass', 'fail', 'skip'].includes(event.Action)).map((event) => event.Test));
}

function escapeRegex(name) {
  return name.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
}

const listed = execFileSync('go', ['test', '-list', '^Test', './cmd/opstool'], {
  cwd: worktree,
  env,
  encoding: 'utf8',
  stdio: ['ignore', 'pipe', 'pipe'],
}).split(/\r?\n/).filter((line) => /^Test/.test(line));
const missing = listed.filter((name) => !knownHangs.has(name));
fs.writeFileSync(outputPath, '');

const allEvents = [];
const hangs = new Set(knownHangs);
let runs = 0;

function runChunk(names) {
  return new Promise((resolve) => {
    if (names.length === 0) {
      resolve();
      return;
    }
    const pattern = '^(' + names.map(escapeRegex).join('|') + ')$';
    const started = Date.now();
    const child = spawn('go', ['test', '-json', '-count=1', '-run', pattern, './cmd/opstool'], {
      cwd: worktree,
      env,
      detached: true,
      stdio: ['ignore', 'pipe', 'pipe'],
    });
    let stdout = '';
    let stderr = '';
    child.stdout.on('data', (chunk) => { stdout += chunk.toString(); });
    child.stderr.on('data', (chunk) => { stderr += chunk.toString(); });
    const timeoutMs = names.length === 1 ? 45000 : 120000;
    const timeout = setTimeout(() => {
      if (process.platform === 'win32' && child.pid) {
        spawn('taskkill', ['/PID', String(child.pid), '/T', '/F'], { stdio: 'ignore' });
      } else {
        child.kill();
      }
    }, timeoutMs);
    child.on('close', async (code, signal) => {
      clearTimeout(timeout);
      runs++;
      fs.appendFileSync(outputPath, stdout);
      if (stderr.trim()) fs.appendFileSync(outputPath, stderr + '\n');
      const events = parseLines(stdout);
      allEvents.push(...events);
      const done = terminalNames(events);
      const unfinished = names.filter((name) => !done.has(name));
      const timedOut = signal === 'SIGTERM' || Date.now() - started >= timeoutMs - 1000;
      if (unfinished.length > 0 && (timedOut || code !== 0)) {
        if (names.length === 1) {
          hangs.add(names[0]);
          console.log('HANG ' + names[0]);
          resolve();
          return;
        }
        const middle = Math.ceil(names.length / 2);
        await runChunk(names.slice(0, middle));
        await runChunk(names.slice(middle));
        resolve();
        return;
      }
      console.log('RUN ' + names.length + ' tests code=' + code + ' signal=' + signal + ' first=' + names[0]);
      resolve();
    });
  });
}

async function main() {
  console.log('listed=' + listed.length + ' knownHangs=' + knownHangs.size + ' scheduled=' + missing.length);
  for (let i = 0; i < missing.length; i += 50) {
    await runChunk(missing.slice(i, i + 50));
  }
  const counts = { passed: 0, failed: 0, skipped: 0 };
  const passed = new Set();
  const failed = new Set();
  const skipped = new Set();
  for (const event of allEvents) {
    if (!event.Test || event.Test.includes('/')) continue;
    if (event.Action === 'pass') passed.add(event.Test);
    if (event.Action === 'skip') skipped.add(event.Test);
    if (event.Action === 'fail') failed.add(event.Test);
  }
  counts.passed = passed.size;
  counts.failed = failed.size;
  counts.skipped = skipped.size;
  const baselinePath = path.join(artifacts, 'baseline-ui-all-partitioned.jsonl');
  const baselineEvents = label === 'final' && fs.existsSync(baselinePath) ? parseLines(fs.readFileSync(baselinePath, 'utf8')) : [];
  const baselineFailed = new Set(baselineEvents.filter((event) => event.Test && !event.Test.includes('/') && event.Action === 'fail').map((event) => event.Test));
  const summary = {
    label,
    root: worktree,
    listed: listed.length,
    scheduled: missing.length,
    knownHangs: [...knownHangs].sort(),
    runs,
    ...counts,
    failed: [...failed].sort(),
    hangs: [...hangs].sort(),
    newFailuresAgainstBaseline: [...failed].filter((name) => !baselineFailed.has(name)).sort(),
    baselineFailuresNotSeenFinally: [...baselineFailed].filter((name) => !failed.has(name)).sort(),
    logPath: path.relative(worktree, outputPath),
  };
  fs.writeFileSync(summaryPath, JSON.stringify(summary, null, 2) + '\n');
  console.log(JSON.stringify(summary, null, 2));
}

main().catch((error) => {
  console.error(error);
  process.exitCode = 1;
});
