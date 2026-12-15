/* Regressione sicurezza lato browser (Node, senza dipendenze).
 *
 * Carica src/sensore.js in un contesto vm con un DOM minimo e verifica che la
 * voce "Aggiungi «...»" non interpreti HTML introdotto dall'utente.
 *
 * Uso: node tests/sicurezza.test.js
 */
'use strict';

const fs = require('fs');
const path = require('path');
const vm = require('vm');
const assert = require('assert');

const sorgente = fs.readFileSync(path.join(__dirname, '..', 'web', 'src', 'sensore.js'), 'utf8');

const sandbox = {
  console,
  sensoreInput: { value: 'zzz<img src=x onerror="window.__selfXss=1">' },
  sensoreList: { innerHTML: '', querySelector: () => null },
  osservatorioSelect: { value: 'mimosa' },
  sensoriSuggeriti: () => [],
  selezione: {
    osservatorio: () => 'mimosa',
    sensore: () => '+',
    sensoreScelto: () => '',
    impostaSensore: () => {}
  },
  sensoreCombo: null,
  sensoreAperto: false,
  sensoreIndiceAttivo: -1
};

vm.runInNewContext(sorgente + `
renderSensoreMenu();
if (sensoreList.innerHTML.indexOf('&lt;img') === -1) {
  throw new Error('la voce nuovo sensore non è stata escapata: ' + sensoreList.innerHTML);
}
if (sensoreList.innerHTML.indexOf('<img') !== -1) {
  throw new Error('HTML non escapato nella voce nuovo sensore: ' + sensoreList.innerHTML);
}
`, sandbox, { filename: 'sensore.js' });

// Verifica diretta anche dell'helper usato dal ramo "esistente".
assert.strictEqual(sandbox.sfuggiSensore('<img src=x onerror=1>'), '&lt;img src=x onerror=1&gt;');

// L'export usa una sessione lato server: il download porta il token e la
// marcatura avviene con una POST esplicita, senza timer di stato nel browser.
const exportSrc = fs.readFileSync(path.join(__dirname, '..', 'web', 'src', 'export.js'), 'utf8');
const chiamate = [];
const sandboxExport = {
  selezione: {
    osservatorio: () => 'mimosa',
    sensore: () => 's1'
  },
  $: id => ({ checked: id === 'fmtCSV' }),
  document: {
    createElement: () => ({
      style: {},
      click() { chiamate.push(['download', this.href]); },
      remove() {}
    }),
    body: { appendChild() {} }
  },
  apiRichiesta: (percorso, metodo, body) => {
    chiamate.push([percorso, metodo, body]);
    if (percorso === '/api/export/session') {
      return Promise.resolve({ token: 'tok-42', max_id: 42 });
    }
    return Promise.resolve({ ok: true });
  },
  aggiornaStatistiche: () => Promise.resolve(),
  updateDashboard: () => {},
  setTimeout: fn => fn(),
  alert: () => {},
  confirm: () => true
};

(async () => {
  vm.runInNewContext(exportSrc + '\nesportaSelezionati();', sandboxExport, { filename: 'export.js' });
  await new Promise(resolve => setImmediate(resolve));
  const sessione = chiamate.find(c => c[0] === '/api/export/session');
  assert.ok(sessione, 'la POST /api/export/session deve essere chiamata');
  assert.strictEqual(sessione[1], 'POST');
  assert.strictEqual(sessione[2].osservatorio, 'mimosa');
  assert.strictEqual(sessione[2].sensore, 's1');
  const commit = chiamate.find(c => c[0] === '/api/export/commit');
  assert.ok(commit, 'la POST /api/export/commit deve essere chiamata');
  assert.strictEqual(commit[1], 'POST');
  assert.strictEqual(commit[2].token, 'tok-42');
  assert.ok(chiamate.some(c => c[0] === 'download' && String(c[1]).indexOf('format=csv') !== -1 && String(c[1]).indexOf('token=tok-42') !== -1));
  console.log('OK: verifiche di sicurezza frontend superate');
})().catch(err => {
  console.error(err);
  process.exit(1);
});
