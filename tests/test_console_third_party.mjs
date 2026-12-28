import assert from "node:assert/strict";
import fs from "node:fs";
import vm from "node:vm";

const html = fs.readFileSync(
  new URL("../vps/fanout/console.html", import.meta.url),
  "utf8",
);
const between = (a, b) =>
  html.slice(html.indexOf(a), html.indexOf(b, html.indexOf(a)));
const c = vm.createContext({
  URL,
  location: { href: "https://console.example.invalid/" },
  subscription: { url: "https://console.example.invalid/sub?token=demo-only" },
  exits: [{ slot: 1 }, { slot: 2 }],
  thirdProxies: [{ id: 10 }, { id: 11 }],
  subSelected: new Set(),
  subThirdSelected: new Set(),
  elements: {
    subAll: { checked: true },
    subDirect: { checked: true },
    subThirdAll: { checked: true },
    subFormat: { value: 'base64' },
  },
});
vm.runInContext(
  "const $ = id => elements[id];\n" +
    between("      function orderedThirdParties()", "      function thirdCheckReason(") +
    between(
      "      function selectedSubURL()",
      "      function renderSubscription()",
    ),
  c,
);
let u = new URL(c.selectedSubURL());
assert.equal(u.searchParams.get('target'),null);
c.elements.subFormat.value='clash';u=new URL(c.selectedSubURL());assert.equal(u.searchParams.get('target'),'clash');
c.elements.subFormat.value='base64';u=new URL(c.selectedSubURL());assert.equal(u.searchParams.get('target'),null);
assert.equal(u.searchParams.get("third"), "1");
assert.equal(u.searchParams.get("slots"), null);
c.elements.subAll.checked = false;
c.elements.subDirect.checked = false;
u = new URL(c.selectedSubURL());
assert.equal(
  u.searchParams.get("vpn"),
  "0",
  "third-party only scope leaked VPN Gate",
);
assert.equal(u.searchParams.get("direct"), "0");
assert.equal(u.searchParams.get("third"), "1");
c.elements.subThirdAll.checked = false;
c.subThirdSelected.add(11);
u = new URL(c.selectedSubURL());
assert.equal(u.searchParams.get("proxies"), "11");
assert.equal(u.searchParams.get("third"), null);
c.subThirdSelected.clear();
assert.equal(c.selectedSubURL(), "", "all empty still generated a scope");
c.subSelected.add(2);
u = new URL(c.selectedSubURL());
assert.equal(u.searchParams.get("slots"), "2");
assert.equal(u.searchParams.get("third"), "0");
// An inherited URL must not override newly selected groups or keep stale IDs.
c.subscription.url += "&slots=1&third=0&proxies=10&vpn=0";
c.elements.subAll.checked = true;
c.elements.subThirdAll.checked = true;
u = new URL(c.selectedSubURL());
assert.equal(u.searchParams.get("slots"), null);
assert.equal(u.searchParams.get("proxies"), null);
assert.equal(u.searchParams.get("vpn"), null);
assert.equal(u.searchParams.get("third"), "1");

// A GET begun before a new check cannot erase its accepted state.
const pending = () => {
  let resolve;
  const promise = new Promise((r) => (resolve = r));
  return { promise, resolve };
};
const old = pending(),
  fresh = pending();
let gets = 0;
const s = vm.createContext({
  thirdEpoch: 0,
  thirdProxies: [{ id: 10, check: { status: "not_tested" } }],
  thirdCountries: [],
  thirdSubmitting: new Set(),
  renderThirdParties() {},
  renderSubscription() {},
  api: (path) =>
    path.endsWith("/check")
      ? Promise.resolve({ status: "running" })
      : ++gets === 1
        ? old.promise
        : fresh.promise,
});
vm.runInContext(
  between(
    "      async function refreshThirdParties()",
    "      async function openThirdParty(",
  ),
  s,
);
const oldGet = s.refreshThirdParties(),
  post = s.checkThirdParty(10);
assert.equal(s.thirdSubmitting.has(10), true);
await new Promise(setImmediate);
fresh.resolve({ proxies: [{ id: 10, check: { status: "running" } }] });
await post;
old.resolve({ proxies: [{ id: 10, check: { status: "not_tested" } }] });
await oldGet;
assert.equal(s.thirdProxies[0].check.status, "running");
assert.equal(s.thirdSubmitting.size, 0);
console.log("Third-party subscription scope and stale-poll regressions passed");

// Group order is visible in the selection page. Returned proxy order and
// changing check results must not move a custom entry between positions.
const scope = between('<h2>选择订阅范围</h2>', '<div class="card pad qr">');
assert(scope.indexOf('id="subDirect"') < scope.indexOf('id="subThirdAll"'));
assert(scope.indexOf('id="subThirdRows"') < scope.indexOf('id="subAll"'));
const elements = Object.fromEntries([
  "managedDirectSection", "managedThirdSection", "managedDirectExit", "managedThirdExits", "thirdRows",
].map(id => [id, {innerHTML: "", hidden: false}]));
const ui = vm.createContext({
  elements, summary: {backend: "native"}, resourcePublicIP: "192.0.2.100",
  AbortController, setTimeout: (f, ms) => ms < 2000 ? setImmediate(f) : setTimeout(f, ms),
  clearTimeout, directEpoch: 0, render() {},
  hostDirect: [{id: 99, enable: true, port: 30999}],
  thirdProxies: [
    {id: 11, name: 'second <custom>', enabled: false, entry_port: 30111, check: {status: "passed", actual_ip: "198.51.100.11", ip_type: "unknown"}},
    {id: 10, name: 'nov proxy-los', enabled: true, entry_port: 30110, subscribe: true, check: {status: "not_tested"}},
  ],
  thirdSubmitting: new Set(), types: {unknown: "未知 / unknown"}, labels: {},
  esc: s => String(s ?? "").replaceAll("&", "&amp;").replaceAll("<", "&lt;").replaceAll('"', "&quot;"),
  country: code => code, date: () => "demo-time", badge: status => `[${status}]`, checkButtonLabel: r => r.status,
});
vm.runInContext("const $ = id => elements[id];\n" +
  between("      function connectionError(", "      async function action(") +
  between("      function orderedThirdParties()", "      function render()") +
  between("      function renderThirdParties()", "      async function refreshThirdParties()"), ui);
ui.renderThirdParties();
const cards = () => elements.managedThirdExits.innerHTML;
assert(cards().indexOf("nov proxy-los") < cards().indexOf("second &lt;custom>"));
assert(cards().includes("自定义 · SOCKS5"));
assert(cards().includes('data-third-edit="10"'));
assert(cards().includes('data-third-toggle="11"'));
assert(cards().includes("未知 / unknown"));
const second = cards().slice(cards().indexOf("second &lt;custom>"));
assert(second.includes("已停用"), "old passed observation hid the disabled state");
ui.thirdProxies[1].name = "updated from resource editor";
ui.thirdSubmitting.add(10);
ui.renderThirdParties();
assert(cards().includes("updated from resource editor"), "resource refresh did not reach exit management");
assert(cards().includes('disabled aria-busy="true"'), "exit card lost immediate check feedback");
ui.thirdProxies = [];
ui.renderThirdParties();
assert(!cards().includes('data-third-edit="10"'), "deleted resource stayed in exit management");
assert(elements.managedDirectExit.innerHTML.includes("192.0.2.100"));
// Rename exactly the selected direct entry, escape display text and preserve the
// scope query. A blank edit explicitly restores the default label.
ui.hostDirect[0].remark = '德国 <backup> & #1';
ui.renderManagedExits();
assert(elements.managedDirectExit.innerHTML.includes('德国 &lt;backup> &amp; #1'));
assert(elements.managedDirectExit.innerHTML.includes('data-direct-remark'));
elements.directRemarkRows = {innerHTML: ''};
let opened = 0;
elements.directRemarkDialog = {showModal() { opened++; }};
ui.openDirectRemarks();
assert.equal(opened, 1);
assert(elements.directRemarkRows.innerHTML.includes('德国 &lt;backup> &amp; #1'));
let request;
ui.api = async (path, body) => { request = {path, body}; };
ui.poll = async () => {};
ui.toast = () => {};
const input = {value: ' 东京 VPS & #2 '};
const button = {dataset: {id: '99'}, closest: () => ({querySelector: () => input})};
await ui.saveDirectRemark(button);
let renameURL = new URL(request.path, 'https://console.invalid/');
assert.equal(renameURL.searchParams.get('id'), '99');
assert.equal(renameURL.searchParams.get('remark'), '东京 VPS & #2');
assert.equal(renameURL.searchParams.get('name_mode'), 'custom');
assert.equal(renameURL.searchParams.has('port'), false);
assert.equal(renameURL.searchParams.has('enable'), false);
input.value = '  ';
await ui.saveDirectRemark(button);
assert.equal(new URL(request.path, 'https://console.invalid/').searchParams.get('remark'), 'VPS 本机直出');
let writes = 0, reads = 0, savedToast = "";
input.value = "东京备用";
ui.toast = text => {savedToast = text;};
ui.api = async (path, body) => {
  if (body !== undefined) {writes++; throw new TypeError("Failed to fetch");}
  assert.equal(path, "api/exits");
  reads++;
  return {host_direct:[{id:99, name_mode:"custom", remark:reads===1?"旧值":input.value}]};
};
const saving = ui.saveDirectRemark(button);
assert(button.disabled && input.disabled);
await ui.saveDirectRemark(button);
await saving;
assert.equal(writes,1);
assert.equal(reads,2);
assert.match(savedToast,/已保存/);
assert.equal(ui.hostDirect[0].remark,input.value);
assert(!button.disabled && !input.disabled);
input.value = "未确认";
ui.api = async (path, body) => {
  if (body !== undefined) {writes++; throw new TypeError("Failed to fetch");}
  return {host_direct:[{id:98, name_mode:"custom", remark:input.value}]};
};
await assert.rejects(ui.saveDirectRemark(button),/无法确认/);
assert.equal(writes,2);
assert.equal(ui.hostDirect[0].remark,"东京备用");
ui.api = async (_,body) => {assert(body); throw new Error("配置校验失败");};
await assert.rejects(ui.saveDirectRemark(button),/配置校验失败/);
assert(!button.disabled && !input.disabled);
console.log("Unified exit sources, shared state and stable source order passed");
