const fs = require('fs');
const path = require('path');
const { spawn } = require('child_process');

const artifacts = 'D:/Codes/DevOpsTool/.cache/core-sql-import-reliability/worktree/artifacts/core-sql-import-reliability/ui';
const summary = JSON.parse(fs.readFileSync(path.join(artifacts, 'final-ui-all-partitioned-summary.json'), 'utf8'));
const tests = summary.hangs;
const env = {
  ...process.env,
  GOTOOLCHAIN: 'local',
  GOCACHE: 'C:/Users/admin/AppData/Local/go-build',
  GOPATH: 'C:/Users/admin/go',
  LocalAppData: 'C:/Users/admin/AppData/Local',
  APPDATA: 'C:/Users/admin/AppData/Roaming',
};
const roots = [
  ['final', 'D:/Codes/DevOpsTool/.cache/core-sql-import-reliability/worktree'],
  ['baseline', 'D:/Codes/DevOpsTool/.cache/core-sql-import-reliability/baseline-2f6530bf'],
];
const results = [];
const logPath = path.join(artifacts, 'final-ui-hang-isolation.jsonl');
fs.writeFileSync(logPath, '');

function run(root, name) {
  return new Promise((resolve) => {
    const started = Date.now();
    const child = spawn('go', ['test', '-json', '-count=1', '-timeout', '4s', '-run', '^' + name + '$', './cmd/opstool'], {
      cwd: root,
      env,
      detached: true,
      stdio: ['ignore', 'pipe', 'pipe'],
    });
    let output = '';
    let timedOut = false;
    child.stdout.on('data', (chunk) => { output += chunk.toString(); });
    child.stderr.on('data', (chunk) => { output += chunk.toString(); });
    const timeout = setTimeout(() => {
      timedOut = true;
      if (process.platform === 'win32' && child.pid) {
        spawn('taskkill', ['/PID', String(child.pid), '/T', '/F'], { stdio: 'ignore' });
      } else {
        child.kill();
      }
    }, 6000);
    child.on('close', (code) => {
      clearTimeout(timeout);
      fs.appendFileSync(logPath, output + '\n');
      let status = 'fail';
      if (timedOut || /test timed out/.test(output)) status = 'timeout';
      if (code === 0) status = 'pass';
      if (/--- SKIP:/.test(output)) status = 'skip';
      const result = { root: path.basename(root), test: name, status, code, timedOut, elapsedMs: Date.now() - started };
      results.push(result);
      console.log(JSON.stringify(result));
      resolve(result);
    });
  });
}

async function main() {
  for (const [label, root] of roots) {
    console.log('START ' + label + ' ' + tests.length);
    for (const name of tests) await run(root, name);
  }
  const byRoot = {};
  for (const label of ['worktree', 'baseline-2f6530bf']) {
    const rows = results.filter((row) => row.root === label);
    byRoot[label] = rows.reduce((acc, row) => {
      acc[row.status] = (acc[row.status] || 0) + 1;
      return acc;
    }, {});
  }
  const finalTimeout = new Set(results.filter((row) => row.root === 'worktree' && row.status === 'timeout').map((row) => row.test));
  const baselineTimeout = new Set(results.filter((row) => row.root === 'baseline-2f6530bf' && row.status === 'timeout').map((row) => row.test));
  const finalFail = new Set(results.filter((row) => row.root === 'worktree' && row.status === 'fail').map((row) => row.test));
  const baselineFail = new Set(results.filter((row) => row.root === 'baseline-2f6530bf' && row.status === 'fail').map((row) => row.test));
  const out = {
    tests: tests.length,
    byRoot,
    finalOnlyTimeouts: [...finalTimeout].filter((name) => !baselineTimeout.has(name)).sort(),
    baselineOnlyTimeouts: [...baselineTimeout].filter((name) => !finalTimeout.has(name)).sort(),
    bothTimeouts: [...finalTimeout].filter((name) => baselineTimeout.has(name)).sort(),
    finalOnlyFailures: [...finalFail].filter((name) => !baselineFail.has(name)).sort(),
    baselineOnlyFailures: [...baselineFail].filter((name) => !finalFail.has(name)).sort(),
    bothFailures: [...finalFail].filter((name) => baselineFail.has(name)).sort(),
    results,
  };
  fs.writeFileSync(path.join(artifacts, 'final-ui-hang-isolation-summary.json'), JSON.stringify(out, null, 2) + '\n');
  console.log(JSON.stringify({ tests: out.tests, byRoot, finalOnlyTimeouts: out.finalOnlyTimeouts, baselineOnlyTimeouts: out.baselineOnlyTimeouts, bothTimeouts: out.bothTimeouts, finalOnlyFailures: out.finalOnlyFailures, baselineOnlyFailures: out.baselineOnlyFailures, bothFailures: out.bothFailures }, null, 2));
}

main().catch((error) => {
  console.error(error);
  process.exitCode = 1;
});
