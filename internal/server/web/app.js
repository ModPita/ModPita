'use strict';
const token = location.hash.slice(1) || (() => { try { return sessionStorage.t } catch { return '' } })();
try { sessionStorage.t = token } catch {}
history.replaceState(null, '', '/');

const $ = s => document.querySelector(s);
const main = $('#main');
const LN = { fabric: 'Fabric', neoforge: 'NeoForge', forge: 'Forge', quilt: 'Quilt' };

// h は要素を作ります。文字は必ずテキストとして入れるので、配布元の文章がHTMLとして動くことはありません。
function h(tag, props, ...kids) {
  const e = document.createElement(tag);
  for (const [k, v] of Object.entries(props || {})) {
    if (v == null || v === false) continue;
    if (k.startsWith('on')) e.addEventListener(k.slice(2), v);
    else if (k === 'class') e.className = v;
    else if (k === 'placeholder' || k === 'aria-label' || k === 'title') e.setAttribute(k, tr(v));
    else if (k in e && typeof v !== 'string') e[k] = v;
    else e.setAttribute(k, v);
  }
  e.append(...kids.flat(9).filter(x => x != null && x !== false).map(tr));
  return e;
}
const icon = (src, s) => {
  const i = h('img', { class: 'ic' + (s ? ' s' : ''), alt: '', loading: 'lazy', src: src || 'icon.svg' });
  i.addEventListener('error', () => { if (!i.src.endsWith('/icon.svg')) i.src = 'icon.svg' });
  return i;
};
async function post(name, body, raw) {
  let r;
  try {
    r = await fetch('/api/' + name, { method: 'POST', headers: { 'X-Token': token }, body: raw ? body : JSON.stringify(body || {}) });
  } catch { throw Error('アプリ本体が終了しています。この画面を閉じて、もう一度起動してください') }
  if (r.status === 403) throw Error('この画面は古くなっています。閉じて、もう一度起動してください');
  if (!r.ok) throw Error((await r.json()).error);
  return r;
}
const api = async (n, b, raw) => (await post(n, b, raw)).json();
let toastT;
function toast(m) {
  const t = $('#toast'); t.textContent = tr(m); t.hidden = false;
  clearTimeout(toastT); toastT = setTimeout(() => t.hidden = true, 9000);
}
const run = fn => async (...a) => { try { await fn(...a) } catch (e) { toast(e.message) } };
function dialog(closed) {
  const d = h('dialog', {});
  d.addEventListener('close', () => { d.remove(); closed && closed() });
  document.body.append(d);
  return d;
}
function ask(title, body, yes, danger) {
  return new Promise(res => {
    const d = dialog(() => res(d.returnValue === 'yes'));
    d.append(h('h2', {}, title), h('div', {}, body), h('div', { class: 'row' },
      yes && h('button', { onclick: () => d.close('') }, 'やめる'),
      h('button', { class: danger ? 'danger' : 'primary', onclick: () => d.close('yes') }, yes || '閉じる')));
    d.showModal();
  });
}
const size = n => n > 1048576 ? (n / 1048576).toFixed(1) + ' MB' : Math.ceil(n / 1024) + ' KB';
const count = n => LANG !== 'ja' ? new Intl.NumberFormat(LANG, { notation: 'compact', maximumFractionDigits: 1 }).format(n) : n >= 1e8 ? (n / 1e8).toFixed(1) + '億回' : n >= 1e4 ? Math.floor(n / 1e4) + '万回' : n + '回';

// ---- 状態 ----
let insts = [], view = { kind: 'new' }, busy = false, onDone = null, updating = false, seq = 0;
const wish = new Map();
let S = { q: '', genre: '', open: false, hits: [], total: 0, combos: null, pick: null, plan: null, name: '', loading: false, err: '' };

async function refresh() {
  const s = await api('status');
  $('#lang').disabled = busy;
  insts = s.instances;
  $('#list').replaceChildren(...insts.length ? insts.map(i =>
    h('button', { 'aria-current': String(view.id === i.id), onclick: () => openInst(i.id) }, raw(i.name), h('small', {}, i.mc + '　' + LN[i.loader] + '　MOD ' + i.mods.length + '個')))
    : [h('small', {}, 'まだありません')]);
  return s.notice;
}

// ---- 系統 ----
const GENRES = [['', 'すべて'], ['shader', '影・シェーダー'], ['optimization', '軽量化'], ['map', '地図・ミニマップ'], ['utility', '便利機能'], ['technology', '工業・機械'], ['magic', '魔法'], ['adventure', '冒険'], ['worldgen', '地形・バイオーム'],
  ['mobs', '動物・モンスター'], ['decoration', '建築・家具'], ['equipment', '武器・道具'], ['food', '食べ物・農業'], ['storage', '収納'], ['transportation', '乗り物・移動'], ['game-mechanics', '遊び方の変更'], ['social', '友だちと遊ぶ'], ['minigame', 'ミニゲーム'], ['cursed', 'ネタ系'], ['library', '前提MOD']];
const LOOKS = [['', '全部'], ['realistic', 'リアル'], ['semi-realistic', 'ややリアル'], ['vanilla-like', 'バニラ風'], ['fantasy', '幻想的'], ['cartoon', 'アニメ風'], ['potato', 'とても軽い'], ['low', '軽め']];
const FIRST = 9;
// genreBar は系統のボタンを作ります。g は {genre, open} を持つ状態で、選ぶと change を呼びます。
function genreBar(g, change) {
  const el = h('div', { class: 'genres' });
  const draw = () => {
    const [top, look = ''] = g.genre.split(':');
    const btn = ([k, v], on, set, cls) => h('button', { class: cls, 'aria-pressed': String(on), onclick: () => { g.genre = set(k); draw(); change() } }, v);
    const all = GENRES.filter(([k], n) => g.open || n < FIRST || k === top);
    el.replaceChildren(h('div', { class: 'chips', role: 'group', 'aria-label': 'MODの系統' }, all.map(x => btn(x, x[0] === top, k => k)),
      h('button', { class: 'x', 'aria-expanded': String(!!g.open), onclick: () => { g.open = !g.open; draw() } }, g.open ? '系統を減らす' : 'ほかの系統も見る')),
      ...top === 'shader' ? [h('div', { class: 'chips looks', role: 'group', 'aria-label': '影の雰囲気' }, LOOKS.map(x => btn(x, x[0] === look, k => k ? 'shader:' + k : 'shader'))),
        h('p', { class: 'sub' }, '影を動かすMOD（Iris Shadersなど）は自動で入ります。')] : []);
  };
  draw(); return el;
}
const genreName = Object.fromEntries([...GENRES, ...LOOKS]);
const tags = m => (m.categories || []).filter(c => genreName[c] && c !== 'library').slice(0, 3).map(c => tr(genreName[c])).join(sep());

// ---- 探す場所（ModrinthとGitHub） ----
const isGH = m => String(m.project_id).startsWith('gh:');
const ghURL = q => /^https?:\/\/(www\.)?github\.com\/[^/]+\/[^/]+/i.test(q);
const find = (g, q, extra) => g.gh ? api('ghsearch', { query: q, offset: extra.offset || 0 }) : api('search', { query: q, genre: g.genre, ...extra });
// finder は「探す場所」の切り替えと、その下の系統や説明をまとめて作ります。
// other は、ほかのサイトの小窓を開く処理です。一覧は切り替わらないので、少し離して置きます。
function finder(g, change, tip, other) {
  const el = h('div', {});
  const draw = () => el.replaceChildren(h('div', { class: 'srcs' }, h('div', { class: 'src', role: 'group', 'aria-label': '探す場所' }, [[false, 'Modrinth'], [true, 'GitHub']].map(([v, t]) =>
    h('button', { 'aria-pressed': String(!!g.gh === v), onclick: () => { if (!!g.gh !== v) { g.gh = v; draw(); change() } } }, t))), h('button', { 'aria-haspopup': 'dialog', onclick: other }, 'ほかのサイト・ファイル')),
    g.gh ? h('p', { class: 'sub tip' }, tip) : genreBar(g, change));
  g.redraw = draw; draw(); return el;
}
// ghOK は、GitHubのMODを選ぶ前に、使えるファイルの有無と注意点を確かめます。
async function ghOK(m) {
  if (!isGH(m)) return true;
  const w = [m.young && '評価が少ないか、公開から間もないページです。有名なMODの名前をまねた偽物もあるので、作者の名前を確かめてください。', m.cheat && 'チート系の機能を含む可能性があります。サーバーによっては、使うとBANされます。'].filter(Boolean);
  if (w.length && !await ask('「' + m.title + '」を選びますか？', h('div', {}, h('p', {}, '作者：' + m.author), w.map(x => h('p', { class: 'warn' }, x)), h('p', { class: 'gap' }, h('button', { onclick: run(() => api('open', { text: 'https://github.com/' + m.project_id.slice(3) })) }, 'GitHubのページを開く'))), '選ぶ')) return false;
  await api('ghready', { ids: [m.project_id] });
  return true;
}

// ---- 説明の翻訳 ----
// 人気のMODは desc/言語.json に用意した説明を使います。残りは、表示言語に合わせてEdge内蔵の翻訳機能で訳します（やめることもできます）。
// 訳文も文字として入れるだけなので、HTMLとして動くことはありません。
let known = {};
const AT = { on: false, want: false, s: null, lang: '', run: 0, memo: new Map(), msg: '' };
const loadDesc = async () => { known = LANG === 'ja' ? await (await fetch('/desc/ja.json')).json() : {} };
// 「Sodium」が「ナトリウム」にならないよう、MODやローダーの名前は目印に替えてから訳します。
const NAMES = ['Fabric API', 'NeoForge', 'Distant Horizons', 'Complementary', 'Embeddium', 'Modrinth', 'Minecraft', 'OptiFine', 'Starlight', 'Mekanism', 'Botania', 'Lithium', 'Phosphor', 'Krypton', 'Indium', 'Oculus', 'Sodium', 'Fabric', 'Quilt', 'Forge', 'Iris', 'JEI', 'REI', 'EMI', 'Create(?= mod| addon| add-on|:)'];
const foreign = s => /[ぁ-んァ-ヶ一-龠가-힣А-я]/.test(s) || !/[a-z]{2}/i.test(s);
// 機械翻訳は「mod」を「モード」（中国語では「模式」）と訳しがちなので、原文に mode がないときだけ直します。
function fixMod(src, out, lang) {
  if (!/\bmods?\b/i.test(src)) return out;
  const mode = /\bmodes?\b/i.test(src);
  if (lang === 'ja') return (mode ? out : out.replace(/モード/g, 'MOD')).replace(/(?<![A-Za-z0-9\/._-])mods?(?![A-Za-z0-9\/._-])/gi, 'MOD');
  return lang === 'zh' && !mode ? out.replace(/模式/g, '\u6a21\u7ec4') : out;
}
async function toLocal(text, title) {
  const key = title + '\n' + text;
  if (AT.memo.has(key)) return AT.memo.get(key);
  const s = AT.s, lang = AT.lang, names = [], own = / |\d|[a-z][A-Z]/.test(title) ? [title.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')] : [];
  const masked = text.replace(new RegExp('(?<![A-Za-z])(?:' + [...own, ...NAMES].join('|') + ')(?![A-Za-z])', 'g'), x => 'XQ' + names.push(x));
  let out = await s.translate(masked);
  // 目印が1つでも欠けたり増えたりしたら、名前を替えずに訳し直します。
  const seen = out.match(/XQ\d+/g) || [];
  if (seen.length !== names.length || names.some((_, i) => !seen.includes('XQ' + (i + 1)))) out = await s.translate(text);
  else out = out.replace(/XQ(\d+)/g, (_, n) => names[n - 1]);
  out = fixMod(text, out, lang);
  if (AT.memo.size > 3000) AT.memo.clear();
  if (s === AT.s) AT.memo.set(key, out);
  return out;
}
function fillDesc(p) {
  const m = p.mod, src = m.description || '', mine = !isGH(m) && Object.hasOwn(known, m.slug) && known[m.slug];
  const set = t => { p.textContent = t; if (t !== src) p.title = src; else p.removeAttribute('title') };
  if (mine) return set(mine);
  const ready = AT.on && AT.s && AT.lang === LANG, hit = ready && AT.memo.get(m.title + '\n' + src);
  set(hit || src);
  if (!hit && ready && !foreign(src)) { const s = AT.s; toLocal(src, m.title).then(t => { if (s === AT.s && AT.on && AT.lang === LANG && t) set(t) }).catch(() => {}) }
}
const fillAll = () => document.querySelectorAll('.desc').forEach(fillDesc);
const say = m => { AT.msg = m; document.querySelectorAll('.auto').forEach(drawAuto) };
function drawAuto(el) {
  el.replaceChildren(...LANG === 'en' ? [] : [h('button', { class: 'x', 'aria-pressed': String(AT.on), onclick: run(() => setAuto(!AT.on)) }, AT.on ? '自動翻訳をやめる' : '英語の説明を自動で翻訳する'), h('span', { class: 'sub', role: 'status' }, AT.msg)]);
}
const autoBar = () => { const el = h('div', { class: 'auto' }); drawAuto(el); return el };
// asked は、本人がボタンで頼んだときです。自動で始めて使えなかったときは、何も言わず原文のままにします。
async function startAuto(asked) {
  const my = ++AT.run, lang = LANG, pair = { sourceLanguage: 'en', targetLanguage: lang };
  const stale = () => my !== AT.run;
  if (AT.s && AT.lang === lang) return fillAll();
  if (AT.s) { AT.s.destroy?.(); AT.s = null; AT.memo.clear() }
  if (lang === 'en') return say(''), fillAll();
  say('翻訳の準備をしています…');
  try {
    if (!('Translator' in self)) throw Error('このブラウザーには翻訳機能がありません。Edgeを最新にしてから試してください');
    if (await Translator.availability(pair) === 'unavailable') throw Error('このパソコンでは、Edgeの翻訳機能を使えません');
    const s = await Translator.create({ ...pair, monitor: m => m.addEventListener('downloadprogress', e => { if (!stale()) say('翻訳の準備をしています… ' + Math.floor(100 * e.loaded / (e.total || 1)) + '%') }) });
    if (stale()) return s.destroy?.();
    AT.s = s; AT.lang = lang; say('機械翻訳なので、誤りがあるかもしれません。説明にマウスを重ねると原文が出ます。'); fillAll();
  } catch (e) {
    if (stale()) return;
    // Edgeは、画面を一度押すまで翻訳を始めさせないことがあります。
    if (e.name === 'NotAllowedError') {
      say('画面のどこかを押すと、翻訳が始まります');
      const go = () => { removeEventListener('click', go, true); removeEventListener('keydown', go, true); if (!stale() && AT.on) startAuto(asked) };
      addEventListener('click', go, true); addEventListener('keydown', go, true);
    } else {
      AT.on = false; say(!asked ? '' : e instanceof DOMException ? '翻訳の準備ができませんでした。ネットの接続を確かめて、もう一度試してください' : e.message);
    }
  }
}
async function setAuto(on) {
  AT.on = AT.want = on;
  await api('setauto', { on });
  if (on) startAuto(true); else { AT.run++; say(''); fillAll() }
}

// ---- 新しく作る ----
let searchBox, hitsBox, boardBox, planBox;
function showNew() {
  view = { kind: 'new' };
  const note = h('div', {});
  refresh().then(n => { if (n) note.replaceChildren(h('p', { class: 'notice' }, n)) }).catch(e => toast(e.message));
  hitsBox = h('div', {}); boardBox = h('div', {}); planBox = h('div', {});
  searchBox = h('input', { type: 'search', placeholder: 'MODの名前（英語の名前が見つけやすいです）', 'aria-label': 'MODを検索' });
  searchBox.value = S.q;
  let t;
  searchBox.addEventListener('input', () => { clearTimeout(t); t = setTimeout(() => { S.q = searchBox.value.trim(); if (ghURL(S.q) && !S.gh) { S.gh = true; S.redraw() } search() }, S.gh ? 900 : 350) });
  main.replaceChildren(note,
    h('h1', {}, '使いたいMODを選ぶと、全部そろうバージョンが分かります'),
    h('p', { class: 'sub' }, 'マイクラのバージョンは、先に決めなくて大丈夫です。'),
    h('div', { class: 'build' },
      h('div', {}, h('h2', {}, 'MODを探す'), searchBox, finder(S, () => search(), 'GitHubのページのURLを貼っても探せます。対応バージョンは、選んだあとに自動で調べます。', () => otherDialog(S.q)), autoBar(), hitsBox),
      h('div', {}, h('h2', {}, '組み合わせ表'), h('p', { class: 'sub' }, '黄色の列は、選んだMODが全部そろっています'), boardBox, planBox)));
  drawBoard(); drawPlan();
  if (S.hits.length) drawHits(); else search();
}
const search = run(async (more) => {
  const my = ++seq, q = S.q;
  if (more !== true) hitsBox.replaceChildren(h('p', { class: 'sub' }, '検索しています…'));
  try {
    const r = await find(S, q, { offset: more === true ? S.hits.length : 0 });
    if (my !== seq) return;
    S.hits = more === true ? S.hits.concat(r.hits || []) : r.hits || []; S.total = r.total;
    drawHits();
  } catch (e) {
    if (my === seq) hitsBox.replaceChildren(h('p', { class: 'warn' }, e.message), h('button', { class: 'more', onclick: () => search() }, 'もう一度検索'));
  }
});
const desc = m => { const p = h('p', { class: 'desc' }); p.mod = m; fillDesc(p); return p };
function hitRow(m, on, label, act) {
  return h('div', { class: 'hit' }, icon(m.icon_url),
    h('div', {}, h('h3', {}, raw(m.title)), desc(m), h('small', { class: 'sub' }, isGH(m) ? `作者 ${m.author}　★${m.stars.toLocaleString()}　更新 ${m.updated}` : m.author + '　ダウンロード ' + count(m.downloads)), m.cheat && h('small', { class: 'tags' }, 'チート系の可能性'), tags(m) && h('small', { class: 'tags' }, tags(m))),
    h('button', { disabled: on, 'aria-label': m.title + 'を' + label, onclick: act }, on ? '選択中' : label));
}
const nothing = (msg, other) => [h('p', { class: 'empty' }, msg), h('button', { class: 'more', onclick: other }, 'ほかのサイトで探す')];
function drawHits() {
  if (view.kind !== 'new') return;
  hitsBox.replaceChildren(...S.hits.length ? [
    h('div', { class: 'hits' }, S.hits.map(m => hitRow(m, wish.has(m.project_id), '選ぶ', run(async e => {
      const b = e.currentTarget; b.disabled = true; if (isGH(m)) b.textContent = tr('確認中…');
      try { if (await ghOK(m)) { wish.set(m.project_id, { ...m, shader: m.project_type === 'shader', gh: isGH(m) }); changed() } } finally { if (view.kind === 'new') drawHits() }
    })))),
    S.hits.length < S.total && h('button', { class: 'more', onclick: () => search(true) }, 'もっと見る')].filter(Boolean)
    : nothing(S.gh ? '見つかりませんでした。英語の名前で試してください。' : '見つかりませんでした。別の系統や英語の名前で試してください。', () => otherDialog(S.q)));
}
let mseq = 0;
async function changed() {
  S.pick = S.plan = null; S.err = '';
  drawHits(); drawPlan();
  const my = ++mseq;
  if (!wish.size) { S.combos = null; S.loading = false; return drawBoard() }
  S.loading = true; drawBoard();
  try {
    const c = await api('matrix', { ids: [...wish.keys()] });
    if (my !== mseq) return;
    S.combos = c;
  } catch (e) { if (my !== mseq) return; S.combos = []; S.err = e.message }
  S.loading = false;
  if (view.kind === 'new') drawBoard();
  if (S.combos.length) choose(S.combos[0]);
}
function drawBoard() {
  if (!wish.size) return boardBox.replaceChildren(h('p', { class: 'empty' }, '左の一覧から、使いたいMODを「選ぶ」で追加してください。'));
  const cs = S.loading ? [] : S.combos || [];
  const cls = c => 'col' + (c.ok.length === wish.size ? ' full' : '') + (c === S.pick ? ' pick' : '');
  boardBox.replaceChildren(h('div', { class: 'board' }, h('table', { class: 'mx' },
    h('thead', {}, h('tr', {}, h('th', { class: 'mod' }), cs.map(c => h('th', { class: cls(c) },
      h('button', { 'aria-pressed': String(c === S.pick), onclick: () => choose(c) }, h('b', {}, c.mc), h('small', {}, LN[c.loader])))))),
    h('tbody', {}, [...wish].map(([id, m]) => h('tr', {},
      h('th', { class: 'mod', scope: 'row' }, h('div', {}, icon(m.icon_url, true), h('span', { title: m.title }, raw(m.title), (m.local || m.shader || m.gh) && h('small', { class: 'sub local' }, m.shader ? '影パック' : m.gh ? 'GitHub' : '手持ち')),
        h('button', { class: 'x', 'aria-label': m.title + 'を外す', onclick: () => { wish.delete(id); changed() } }, '✕'))),
      cs.map(c => c.ok.includes(id) ? h('td', { class: cls(c) }, c.beta.includes(id) ? h('span', { class: 'beta' }, 'テスト版') : c.unsure.includes(id) ? h('span', { class: 'beta' }, 'たぶん') : '●') : h('td', { class: cls(c) + ' no' }, 'なし'))))),
    cs.length > 0 && h('tfoot', {}, h('tr', {}, h('th', { class: 'mod' }), cs.map(c => h('td', { class: cls(c) }, c.ok.length === wish.size ? '全部そろう' : (wish.size - c.ok.length) + '個足りない')))))),
    ...(S.loading ? [h('p', { class: 'sub' }, '組み合わせを計算しています…')] : S.err ? [h('p', { class: 'warn' }, S.err), h('button', { onclick: changed }, 'もう一度計算')] :
      cs.length ? (cs[0].ok.length < wish.size ? [h('p', { class: 'notice' }, '全部がそろう組み合わせはありません。足りないMODを外すか、別のMODに替えてください。')] : [])
        : [h('p', { class: 'notice' }, '対応している組み合わせが見つかりませんでした。')]));
}
let pseq = 0;
async function choose(c) {
  S.pick = c; S.plan = null; S.err = '';
  if (view.kind === 'new') { drawBoard(); drawPlan() }
  const my = ++pseq;
  try {
    const p = await api('plan', { mc: c.mc, loader: c.loader, ids: c.ok });
    if (my !== pseq || S.pick !== c) return;
    S.plan = p;
  } catch (e) { if (my !== pseq) return; toast(e.message); S.pick = null; if (view.kind === 'new') drawBoard() }
  if (view.kind === 'new') drawPlan();
}
const amount = l => { const n = l.filter(x => x.shader).length; return [l.length - n && `MOD ${l.length - n}個`, n && `影パック ${n}個`].filter(Boolean).join('と') };
function drawPlan() {
  if (!S.pick) return planBox.replaceChildren();
  const c = S.pick, p = S.plan;
  if (!p) return planBox.replaceChildren(h('div', { class: 'result' }, '必要な前提MODを調べています…'));
  const deps = p.items.filter(i => i.neededBy), out = [...wish].filter(([id]) => !c.ok.includes(id)).map(([, m]) => m.title);
  const name = h('input', { type: 'text', maxlength: '40', placeholder: '例：友だちとサバイバル', 'aria-label': '構成の名前' });
  name.value = S.name; name.oninput = () => S.name = name.value;
  planBox.replaceChildren(h('div', { class: 'result' },
    h('h2', {}, c.mc + ' と ' + LN[c.loader] + ' で作る'),
    h('p', {}, `${amount(p.items)}、合計 ${size(p.items.reduce((a, i) => a + i.size, 0))}`),
    deps.length > 0 && h('div', {}, h('p', { class: 'sub' }, '前提MODも一緒に入ります'), h('ul', {}, deps.map(i => h('li', {}, h('span', {}, raw(i.title)), h('small', { class: 'sub' }, i.neededBy + ' が使用'))))),
    out.length > 0 && h('p', { class: 'warn' }, 'この組み合わせでは入らないMOD：' + out.join(sep())),
    p.problems.map(x => h('p', { class: 'warn' }, x)),
    h('div', { class: 'form' }, h('label', {}, h('span', {}, '構成の名前'), name),
      h('div', {}, h('button', { class: 'go', disabled: busy, onclick: run(async () => {
        await startJob('create', { name: S.name || c.mc + ' ' + LN[c.loader], mc: c.mc, loader: c.loader, ids: c.ok }, false, r => { wish.clear(); S.combos = S.pick = S.plan = null; S.name = ''; openInst(r.id); toast('「' + r.name + '」を導入しました') });
      }) }, 'まとめて導入する')))));
}

// ---- 構成の画面 ----
let cur, tab = 'mods';
const openInst = run(async (id, t) => {
  const i = await api('instance', { id });
  if (view.id !== id || t) tab = t || 'mods';
  view = { kind: 'inst', id }; cur = i;
  await refresh(); drawInst();
});
// putAway は構成を一覧とランチャーから外します。間違えて押しても、確かめてから進みます。
async function putAway(i) {
  if (!await ask('「' + i.name + '」を片付けますか？', h('p', {}, 'ランチャーと一覧から外れます。ワールドやMODは退避フォルダーに残ります。'), '片付ける', true)) return;
  const r = await api('trash', { id: i.id });
  showNew(); ask('片付けました', h('div', {}, h('p', {}, '退避した場所'), h('p', { class: 'path' }, raw(r.path))));
}
function drawInst() {
  const i = cur, body = h('div', {});
  const tabs = { mods: 'MOD', check: '調子を見る', share: '共有', set: '設定' };
  main.replaceChildren(
    h('div', { class: 'head' }, h('div', {}, h('h1', {}, raw(i.name)), h('p', { class: 'sub' }, `マイクラ ${i.mc}、${LN[i.loader]} ${i.loaderVersion}`)),
      h('div', { class: 'acts' }, h('button', { class: 'danger', onclick: run(() => putAway(i)) }, '構成を片付ける'), h('button', { class: 'go', onclick: run(async () => { await api('play', { id: i.id }); toast('公式ランチャーを開きます。「' + i.name + '」が選ばれているのを確かめて、プレイを押してください') }) }, '遊ぶ'))),
    h('div', { class: 'tabs', role: 'tablist' }, Object.entries(tabs).map(([k, v]) => h('button', { role: 'tab', 'aria-selected': String(k === tab), onclick: () => { tab = k; drawInst() } }, v))),
    body);
  ({ mods: tabMods, check: tabCheck, share: tabShare, set: tabSet })[tab](body, i);
}
// todoBox は、パックに書かれていて、まだ入っていないMODをそろえる欄です。
function todoBox(i) {
  const auto = h('button', { class: 'primary', onclick: run(async () => {
    auto.disabled = true; auto.textContent = tr('探しています…');
    try {
      const m = await api('todomatch', { id: i.id });
      if (!m.length) return void await ask('Modrinthでは見つかりませんでした', h('p', {}, '残りは、一覧の「入れる」からCurseForgeのページを開いてダウンロードしてください。'));
      if (!await ask(`${m.length}個をModrinthから入れますか？`, h('div', {}, h('p', {}, 'パックの作者が指定した版とは、少し違うことがあります。'), h('p', { class: 'sub gap' }, m.map(x => x.name).join(sep()))), '入れる')) return;
      await startJob('add', { id: i.id, ids: m.map(x => x.id) }, false, r => { openInst(r.id, 'mods'); toast(r.todo.length ? `残りは${r.todo.length}個です` : '全部そろいました') });
    } finally { auto.disabled = false; auto.textContent = tr('Modrinthにある分をまとめて入れる') }
  }) }, 'Modrinthにある分をまとめて入れる');
  return h('div', { class: 'result todo' }, h('h2', {}, `まだ入っていないMODが${i.todo.length}個あります`),
    h('p', {}, 'CurseForgeのパックは、MODの一覧だけが入ったファイルです。まずまとめて入れ、残りは1つずつダウンロードしてください。'), h('p', { class: 'gap' }, auto),
    h('div', { class: 'hits scroll' }, i.todo.map(t => h('div', { class: 'hit two' }, h('h3', {}, raw(tr(t.name))), h('div', { class: 'row' },
      h('button', { 'aria-label': t.name + 'を入れる', onclick: () => otherDialog(t.url) }, '入れる'),
      h('button', { class: 'x', 'aria-label': t.name + 'を一覧から消す', onclick: run(async () => { cur = await api('tododone', { id: i.id, name: t.name }); drawInst() }) }, '一覧から消す'))))));
}
function tabMods(body, i) {
  if (i.todo.length) body.append(todoBox(i));
  body.append(h('div', { class: 'row' },
    h('button', { class: 'primary', onclick: () => addDialog('') }, 'MODを検索して追加'),
    h('button', { onclick: otherDialog }, 'ほかのサイトから入れる'),
    h('button', { onclick: () => pick('.jar,.zip,.mrpack', true, openFiles) }, '手持ちのファイル・ZIPを追加'),
    h('span', { class: 'sub' }, 'ファイルをこの画面に落としても追加できます')));
  if (!i.mods.length) body.append(h('p', { class: 'empty more' }, 'MODはまだ入っていません。'));
  else body.append(h('div', { class: 'board' }, h('table', { class: 'mods' }, i.mods.map(m => {
    const cb = h('input', { type: 'checkbox', checked: m.enabled, 'aria-label': m.title + 'を使う', onchange: run(async () => {
      try { cur = await api('toggle', { id: i.id, file: m.file, on: cb.checked }) } finally { drawInst() }
    }) });
    return h('tr', { class: m.enabled ? '' : 'off' }, h('td', {}, icon(m.icon, true)),
      h('td', {}, h('h3', {}, raw(m.title)), h('small', { class: 'sub' }, m.number + (m.neededBy ? '　前提MOD（' + m.neededBy + ' が使用）' : '') + (m.repo ? '　GitHubから' : m.projectId ? '' : '　手動で追加'))),
      h('td', {}, h('label', { class: 'sw' }, cb, m.enabled ? 'オン' : 'オフ'), ' ', h('button', { class: 'x', onclick: run(async () => {
        if (!await ask('「' + m.title + '」を外しますか？', h('p', {}, 'MODのファイルを構成から消します。ワールドにこのMODのブロックがある場合、消えることがあります。一時的に止めるだけなら「オフ」が安全です。'), '外す', true)) return;
        cur = await api('remove', { id: i.id, file: m.file }); refresh(); drawInst();
      }) }, '外す')));
  }))));
  tabShaders(body, i);
}
function tabShaders(body, i) {
  const none = !i.shaders.some(m => m.enabled);
  const radio = (file, on, label) => h('label', { class: 'sw' }, h('input', { type: 'radio', name: 'shader', checked: on, 'aria-label': label, onchange: run(async () => {
    try { cur = await api('useshader', { id: i.id, file }) } finally { drawInst() }
    toast(file ? '次の起動から、この影を使います' : '次の起動から、影なしになります');
  }) }), on ? '使用中' : '使う');
  body.append(h('div', { class: 'row gap' }, h('h2', {}, '影（シェーダー）'), h('button', { onclick: () => addDialog('', 'shader') }, '影を探す')));
  if (!i.shaders.length) return body.append(h('p', { class: 'sub' }, '影パックを入れると、光や水の見た目が変わります。'));
  body.append(h('div', { class: 'board' }, h('table', { class: 'mods' }, i.shaders.map(m => h('tr', {}, h('td', {}, icon(m.icon, true)),
    h('td', {}, h('h3', {}, raw(m.title)), h('small', { class: 'sub' }, m.number)),
    h('td', {}, radio(m.file, m.enabled, m.title + 'を使う'), ' ', h('button', { class: 'x', onclick: run(async () => {
      if (!await ask('「' + m.title + '」を外しますか？', h('p', {}, '影パックのファイルを構成から消します。ワールドには影響しません。'), '外す', true)) return;
      cur = await api('removeshader', { id: i.id, file: m.file }); drawInst();
    }) }, '外す')))), h('tr', {}, h('td', {}), h('td', {}, h('h3', {}, '影なし')), h('td', {}, radio('', none, '影を使わない'))))),
    h('p', { class: 'sub more' }, '影で重くなったときは「影なし」か、「とても軽い」「軽め」の影に替えてください。'));
}
function addDialog(q, genre = '') {
  const i = cur, d = dialog(), box = h('div', {}), inp = h('input', { type: 'search', 'aria-label': 'MODを検索', placeholder: 'MODの名前' });
  const g = { genre, open: false, gh: false }, note = h('div', { role: 'status' });
  d.classList.add('wide');
  inp.value = q;
  let t, my = 0, hits = [];
  const have = new Set([...i.mods, ...i.shaders].flatMap(m => [m.projectId, m.repo && 'gh:' + m.repo]));
  const add = m => async e => {
    const b = e.currentTarget; b.disabled = true; note.replaceChildren();
    try {
      if (isGH(m)) b.textContent = tr('確認中…');
      if (!await ghOK(m)) { b.disabled = false; b.textContent = tr('追加'); return }
      const p = await api('planadd', { id: i.id, ids: [m.project_id] });
      const bad = [...p.missing.map(x => `「${x}」の対応版がありません`), ...p.problems], extra = p.items.filter(x => x.neededBy && !x.replaces), swap = p.items.filter(x => x.replaces);
      if (!p.items.some(x => x.projectId === m.project_id)) throw Error(bad.map(tr).join(LANG === 'ja' ? '。' : ' ') || '追加できるファイルがありません');
      d.close();
      if (!await ask('「' + m.title + '」を追加しますか？', h('div', {}, extra.length > 0 && h('p', {}, '前提MODも一緒に入ります：' + extra.map(x => x.title).join(sep())),
        swap.map(x => h('p', {}, `「${x.title}」は、${x.neededBy} に合う版（${x.number}）へ入れ替えます`)), bad.map(x => h('p', { class: 'warn' }, x))), '追加する')) return;
      await startJob('add', { id: i.id, ids: [m.project_id] }, false, r => { openInst(r.id, 'mods'); toast('追加しました') });
    } catch (x) { b.disabled = false; b.textContent = tr('追加'); if (d.open) note.replaceChildren(h('p', { class: 'warn' }, x.message)); else toast(x.message) }
  };
  const other = () => { const v = inp.value.trim(); d.close(); otherDialog(v) };
  const go = async more => {
    const n = ++my; if (!more) { hits = []; box.replaceChildren(h('p', { class: 'sub' }, '検索しています…')) }
    try {
      const r = await find(g, inp.value.trim(), { mc: i.mc, loader: i.loader, offset: hits.length });
      if (n !== my) return;
      hits = hits.concat(r.hits || []);
      box.replaceChildren(...hits.length ? [h('div', { class: 'hits' }, hits.map(m => {
        const on = have.has(m.project_id), row = hitRow(m, on, '追加', add(m));
        if (on) row.lastChild.textContent = tr('導入済み');
        return row;
      })), hits.length < r.total && h('button', { class: 'more', onclick: () => go(true) }, 'もっと見る')].filter(Boolean) : nothing(g.gh ? '見つかりませんでした。英語の名前で試してください。' : `この条件で ${i.mc} に対応したものは見つかりませんでした。別の系統や英語の名前で試してください。`, other));
    } catch (e) { if (n === my) box.replaceChildren(h('p', { class: 'warn' }, e.message)) }
  };
  inp.addEventListener('input', () => { clearTimeout(t); t = setTimeout(() => { if (ghURL(inp.value.trim()) && !g.gh) { g.gh = true; g.redraw() } go() }, g.gh ? 900 : 350) });
  d.append(h('div', { class: 'head' }, h('div', {}, h('h2', {}, 'MODを追加'), h('p', { class: 'sub' }, `${i.mc}（${LN[i.loader]}）で動くものだけを追加できます`)), h('button', { onclick: () => d.close() }, '閉じる')),
    inp, finder(g, () => go(), `「追加」を押すと、${i.mc}（${LN[i.loader]}）用のファイルがあるかを調べます。`, other), autoBar(), note, box);
  d.showModal(); go();
}
// ---- ほかのサイトのファイル ----
const mcText = s => LANG !== 'ja' ? s.replace(/\[([\d.]+)\]/g, '$1').replace(/\[([\d.]+),\s*\)/g, '≥$1').replace(/\[([\d.]+),\s*([\d.]+)\)/g, '≥$1 <$2').replace(/\[([\d.]+),\s*([\d.]+)\]/g, '$1 – $2').replace(/~([\d.]+)-?/g, '$1.x').replaceAll(' または ', ' / ') : s.replace(/\[([\d.]+)\]/g, '$1').replace(/\[([\d.]+),\s*\)/g, '$1 以上').replace(/\[([\d.]+),\s*([\d.]+)\)/g, '$1 以上 $2 未満').replace(/\[([\d.]+),\s*([\d.]+)\]/g, '$1 〜 $2').replace(/>=\s*([\d.]+)-?/g, '$1 以上').replace(/<\s*([\d.]+)-?/g, '$1 未満').replace(/~([\d.]+)-?/g, '$1 系');
const about = s => s.shader ? '影パック（シェーダー）' : [s.loaders.map(l => LN[l]).join('・') || tr('ローダー不明'), s.mc ? tr('マイクラ ' + mcText(s.mc)) + (s.guess ? tr('（ファイル名から推定）') : '') : tr('対応バージョン不明')].join(sep());
// take は預かったファイルを、新規作成なら表に、構成の画面ならその構成に入れます。
async function take(st) {
  if (view.kind === 'new') {
    wish.set(st.key, { title: st.title, icon_url: st.icon, local: true, shader: st.shader });
    await changed(); return true;
  }
  const id = cur.id, r = await api('addstaged', { id, file: st.key, on: false });
  if (r.warnings && r.warnings.length) {
    if (!await ask('「' + st.title + '」はこのままでは動かない可能性があります', h('ul', {}, r.warnings.map(w => h('li', {}, w))), 'それでも入れる')) return false;
    await api('addstaged', { id, file: st.key, on: true });
  }
  cur = await api('instance', { id }); return true;
}
async function settle(n) { // 入れ終わったら一覧を更新し、足りないものがあれば知らせる
  if (!n || view.kind !== 'inst') return;
  const f = await api('check', { id: cur.id });
  await openInst(cur.id, f.length ? 'check' : 'mods');
  toast(f.length ? n + '個のMODを入れました。あと' + f.length + '件、直すところがあります' : n + '個のMODを入れました');
}
const skippedMsg = l => l && l.length ? '読み取れずに飛ばしたファイル：' + l.join(sep()) : '';
// stageFile は、.jar か .zip を1つ調べて、いま開いている画面に入れます。入れた数を返します。
async function stageFile(f) {
  const r = await api('stage?name=' + encodeURIComponent(f.name), f, true);
  let n = 0;
  if (view.kind === 'new') {
    for (const st of r.items) wish.set(st.key, { title: st.title, icon_url: st.icon, local: true, shader: st.shader });
    n = r.items.length;
    if (n) { changed(); toast(`「${f.name}」から${n}個を選びました。動くバージョンを右の表で選んでください`) }
  } else for (const st of r.items) {
    try { if (await take(st)) n++ } catch (e) { if (!await ask('「' + st.title + '」は入れられませんでした', h('p', {}, e.message), r.items.length > 1 ? '残りを続ける' : '')) break }
  }
  if (r.skipped && r.skipped.length) await ask('一部のファイルを飛ばしました', h('p', {}, skippedMsg(r.skipped)));
  return n;
}
// openFiles は、どこから渡されたファイルでも、中身を見て合う読み込み方に振り分けます。
const openFiles = run(async (files, fresh) => {
  let n = 0;
  for (const f of files) {
    try {
      if (/\.(mrpack|zip)$/i.test(f.name)) {
        toast('「' + f.name + '」を調べています…');
        const p = await api('readpack', f, true);
        $('#toast').hidden = true;
        if (p.type !== 'mods') { await importPack(f, p); return }
      }
      if (fresh === true && view.kind !== 'new') showNew();
      n += await stageFile(f);
    } catch (e) { await ask('読み込めませんでした', h('p', {}, e.message)) }
  }
  await settle(n);
});
function otherDialog(url) {
  const inst = view.kind === 'inst' ? cur : null, id = inst ? inst.id : '';
  let n = 0, last = '', timer, open = true;
  const d = dialog(() => { open = false; clearTimeout(timer); settle(n).catch(e => toast(e.message)) });
  d.classList.add('wide');
  const inp = h('input', { type: 'text', 'aria-label': 'MODの名前かURL', placeholder: 'MODの名前、または配布ページのURL' });
  const acts = h('div', { class: 'row' }), note = h('div', { role: 'status' }), gh = h('div', {}), box = h('div', {}), state = h('p', { class: 'sub' }, '準備しています…');
  const say = (m, bad) => note.replaceChildren(m ? h('p', { class: bad ? 'warn' : 'notice' }, m) : '');
  const act = fn => async e => { const b = e.currentTarget; b.disabled = true; say(''); try { await fn() } catch (x) { say(x.message, true) } b.disabled = false };
  const go = u => act(async () => { await api('open', { text: u }); say('ブラウザーで開きました。ファイルをダウンロードすると、下に出ます。') });
  const card = st => {
    const got = h('button', { class: st.warnings.length ? '' : 'primary', onclick: act(async () => { if (await take(st)) { n++; got.replaceWith(h('b', {}, inst ? '入れました' : '選びました')) } }) }, inst ? '入れる' : '選ぶ');
    return h('div', { class: 'find' + (st.warnings.length ? ' stop' : '') }, h('div', { class: 'head' }, h('div', {}, h('h3', {}, raw(st.title)), h('p', { class: 'sub' }, about(st)),
      h('p', { class: 'sub' }, st.known ? 'Modrinthにある公式ファイルと同じ中身です' : '配布元は確認できていません。入手したページが作者のものか確かめてください'), st.warnings.map(w => h('p', { class: 'warn' }, w))), got));
  };
  const drawActs = () => {
    const v = inp.value.trim(), e = encodeURIComponent(v), mc = inst ? inst.mc : '', isURL = /^https?:\/\//i.test(v);
    gh.replaceChildren();
    const slug = v.match(/^https?:\/\/(?:www\.)?modrinth\.com\/(?:mod|plugin)\/([\w-]+)/i);
    if (slug) acts.replaceChildren(h('button', { class: 'primary', onclick: act(async () => {
      const p = await api('project', { text: slug[1] });
      if (inst) { d.close(); addDialog(p.title) } else { wish.set(p.id, { title: p.title, icon_url: p.icon_url }); changed(); d.close() }
    }) }, inst ? 'このMODを追加' : 'このMODを選ぶ'));
    else if (/^https?:\/\/(www\.)?github\.com\/[^/]+\/[^/]+/i.test(v)) acts.replaceChildren(h('button', { class: 'primary', onclick: act(async () => {
      let fs = await api('github', { text: v });
      if (!fs.length) return say('公開されている .jar がありません。ページを開いて、ほかの配布先がないか確かめてください。');
      if (mc) fs = [...fs.filter(f => (f.name + f.release).includes(mc)), ...fs.filter(f => !(f.name + f.release).includes(mc))];
      gh.replaceChildren(h('div', { class: 'hits scroll' }, fs.slice(0, 40).map(f => h('div', { class: 'hit two' }, h('div', {}, h('h3', {}, f.name), h('small', { class: 'sub' }, f.release + '　' + size(f.size))),
        h('button', { onclick: act(async () => { const r = await api('githubget', { id, text: v, file: f.url }); gh.replaceChildren(...r.map(card)) }) }, '取り込む')))));
    }) }, 'GitHubのファイルを一覧にする'), h('button', { onclick: go(v) }, 'ページを開く'));
    else if (isURL) acts.replaceChildren(h('button', { class: 'primary', onclick: go(v) }, 'ページを開く'));
    else acts.replaceChildren(
      h('button', { class: 'primary', onclick: go('https://www.curseforge.com/minecraft/search?class=mc-mods&search=' + e + (mc ? '&version=' + mc : '')) }, 'CurseForgeで探す'),
      h('button', { onclick: go('https://github.com/search?type=repositories&q=' + encodeURIComponent((v + ' minecraft mod').trim())) }, 'GitHubで探す'),
      h('button', { onclick: go('https://www.google.com/search?q=' + encodeURIComponent(((LANG === 'ja' ? 'マイクラ MOD ' : 'Minecraft mod ') + v + ' ' + mc).trim())) }, 'Webで探す'));
  };
  const poll = async () => {
    try {
      const fs = await api('watchpoll', { id }), k = JSON.stringify(fs);
      if (k !== last) { last = k; box.replaceChildren(...fs.map(f => [f.error && h('p', { class: 'warn' }, f.error), ...(f.items || []).map(card)]).flat().filter(Boolean)) }
    } catch (e) { say(e.message, true) }
    if (open) timer = setTimeout(poll, 1500);
  };
  inp.addEventListener('input', drawActs);
  d.append(h('h2', {}, 'ほかのサイトから入れる'),
    h('p', { class: 'sub' }, inst ? `マイクラ ${inst.mc}、${LN[inst.loader]} 用のファイルを選んでください。` : '入手したファイルも、組み合わせ表に加わります。'),
    inp, acts, note, gh, h('h3', { class: 'gap' }, '届いたファイル'), state, box,
    h('p', { class: 'sub gap' }, 'MODはパソコン上で動くプログラムです。作者のページか、作者が案内しているサイトから入手してください。このアプリでウイルスの検査はできません。'),
    h('div', { class: 'row' }, h('button', { onclick: () => pick('.jar,.zip', true, fs => { d.close(); openFiles(fs) }) }, 'ファイルを選んで入れる'), h('button', { onclick: () => d.close() }, '閉じる')));
  if (typeof url === 'string') inp.value = url;
  drawActs(); d.showModal(); inp.focus();
  api('watchstart').then(r => { state.textContent = tr('ブラウザーでダウンロードすると、ここに自動で出ます。見ているのは、この画面を開いている間に増えた .jar と .zip だけです（' + r.dir + '）'); poll() }).catch(e => state.textContent = tr(e.message));
}
function findings(list, box, okText) {
  box.replaceChildren(...list.length ? list.map(f => h('div', { class: 'find ' + f.level }, h('h3', {}, f.title), h('p', {}, f.fix),
    h('div', { class: 'row' }, f.find && [h('button', { class: 'primary', onclick: () => addDialog(f.find) }, '前提MODを探す'), h('button', { onclick: otherDialog }, 'ほかのサイトで探す')],
      (f.files || []).map(x => cur.mods.find(m => m.file === x)).filter(m => m && m.enabled).map(m => h('button', { onclick: run(async () => { cur = await api('toggle', { id: cur.id, file: m.file, on: false }); drawInst(); toast('「' + m.title + '」をオフにしました') }) }, '「' + m.title + '」をオフにする'))))) : [h('p', { class: 'good' }, okText)]);
}
function tabCheck(body, i) {
  const a = h('div', {}, h('p', { class: 'sub' }, '確認しています…')), b = h('div', {}), ta = h('textarea', { rows: '4', 'aria-label': 'ログの文章', placeholder: 'ここにログを貼り付け' });
  body.append(h('section', { class: 'block' }, h('h2', {}, '起動前チェック'), h('p', { class: 'sub' }, '前提MODの不足、ローダー違い、重複などを、MODの中身から調べます。'), a),
    h('section', { class: 'block' }, h('h2', {}, '起動しない・落ちるとき'), h('p', { class: 'sub' }, '最後に遊んだときのログを読み、原因と直し方を日本語で出します。ログは外部に送りません。'),
      h('div', { class: 'row more' }, h('button', { class: 'primary', onclick: () => diag('') }, 'ログを調べる'), h('button', { onclick: () => { ta.hidden ? (ta.hidden = false, ta.focus()) : ta.value.trim() ? diag(ta.value) : toast('ログを貼り付けてから押してください') } }, '貼り付けて調べる')), ta, b));
  body.append(h('section', { class: 'block' }, h('h2', {}, '不具合を報告するとき'), h('p', { class: 'sub' }, 'アプリの版、マイクラの版、MODの一覧をコピーします。構成の名前やフォルダーの場所は入りません。'),
    h('p', { class: 'more' }, h('button', { onclick: run(async () => { await navigator.clipboard.writeText((await api('report', { id: i.id })).text); toast('コピーしました。報告の文章に貼り付けてください') }) }, '報告用の情報をコピー'))));
  ta.hidden = true;
  api('check', { id: i.id }).then(r => findings(r, a, '問題は見つかりませんでした。')).catch(e => a.replaceChildren(h('p', { class: 'warn' }, e.message)));
  const diag = run(async text => {
    const r = await api('diagnose', { id: i.id, text });
    if (!r.found) return b.replaceChildren(h('p', { class: 'notice more' }, 'まだログがありません。一度起動してから試してください。'));
    findings(r.findings, b, '知っている原因には当てはまりませんでした。落ちたのに何も出ないときは、最近追加したMODからオフにして試してください。');
  });
}
function tabShare(body, i) {
  const cb = h('input', { type: 'checkbox' });
  const own = i.mods.filter(m => m.enabled && !m.url);
  body.append(h('section', { class: 'block' }, h('h2', {}, '同じ構成を友だちに渡す'),
    h('p', {}, 'オンになっているMODの一覧を、1つのファイルにします。受け取った人は「ZIP・共有を読み込む」を押すだけで、同じバージョンがそろいます。MOD本体は入らず、配布元から直接ダウンロードされます。'),
    own.length > 0 && h('p', { class: 'warn' }, '次のMODは配布元が分からないため、共有ファイルに入りません。入手先を別に伝えてください：' + own.map(m => m.title).join(sep())),
    h('p', { class: 'more' }, h('label', { class: 'sw' }, cb, 'MODの設定も入れる')), h('p', { class: 'sub' }, '設定にパスワードなどを書いたMODがある場合は、入れないでください。'),
    h('p', { class: 'more' }, h('button', { class: 'primary', onclick: run(async () => {
      const r = await post('export', { id: i.id, config: cb.checked }), url = URL.createObjectURL(await r.blob());
      h('a', { href: url, download: decodeURIComponent(r.headers.get('X-Name')) }).click();
      setTimeout(() => URL.revokeObjectURL(url), 30000); toast('ダウンロードフォルダーに保存しました');
    }) }, '共有ファイルを保存'))));
}
function tabSet(body, i) {
  const name = h('input', { type: 'text', maxlength: '40' }), mem = h('select', {}, [2, 3, 4, 6, 8, 10, 12, 16].map(n => h('option', { value: String(n) }, n + ' GB')));
  name.value = i.name; mem.value = String(i.memory);
  body.append(h('section', { class: 'block form' }, h('label', {}, h('span', {}, '名前'), name), h('label', {}, h('span', {}, 'メモリの割り当て'), mem),
    h('p', { class: 'sub' }, '4GBで始め、足りないときだけ増やしてください。パソコンのメモリの半分までが目安です。'),
    h('div', {}, h('button', { class: 'primary', onclick: run(async () => { cur = await api('settings', { id: i.id, name: name.value, memory: +mem.value }); await refresh(); drawInst(); toast('保存しました') }) }, '保存'))),
    h('section', { class: 'block' }, h('h2', {}, 'フォルダー'), h('p', {}, 'ワールドやスクリーンショットは、構成ごとに別々に保存されます。'), h('p', { class: 'more' }, h('button', { onclick: run(() => api('folder', { id: i.id })) }, 'フォルダーを開く'))));
}

// ---- 進み具合 ----
async function startJob(name, body, raw, done) {
  busy = true; $('#lang').disabled = true; onDone = done; job('準備しています', 0, 0);
  if (view.kind === 'new') drawPlan();
  try { await api(name, body, raw) } catch (e) {
    busy = false; $('#lang').disabled = false; onDone = null; $('#job').hidden = true;
    if (view.kind === 'new') drawPlan();
    throw e;
  }
}
function job(m, d, t) {
  const j = $('#job'); j.hidden = false;
  const p = h('progress', t ? { max: t, value: d } : {});
  j.replaceChildren(h('span', {}, m + (t ? `（${d} / ${t}）` : '')), p, h('button', { onclick: run(() => api('cancel')) }, '中止'));
}
function events() {
  const es = new EventSource('/events?t=' + token);
  es.onmessage = e => {
    const m = JSON.parse(e.data);
    if (m.kind === 'progress') { if (busy) job(m.message, m.done, m.total); return }
    if (!busy) return;
    busy = false; $('#lang').disabled = false; $('#job').hidden = true;
    if (m.kind === 'done') onDone && onDone(m.result);
    else { ask(updating ? '更新できませんでした' : '導入できませんでした', h('p', {}, m.message)); if (view.kind === 'new') drawPlan(); else openInst(view.id) }
    onDone = null; updating = false;
  };
}

// ---- ファイルの受け取り ----
function pick(accept, multiple, fn) {
  const p = $('#pick'); p.accept = accept; p.multiple = multiple; p.value = '';
  p.onchange = () => p.files.length && fn([...p.files]); p.click();
}
const KIND = { mrpack: '共有ファイル', curse: 'CurseForgeのMODパック', folder: 'ほかのランチャーの構成' };
async function importPack(f, p) {
  if (busy) throw Error('ほかの導入が終わってから試してください');
  const some = l => l.slice(0, 8).join(sep()) + (l.length > 8 ? ` ほか${l.length - 8}個` : '');
  if (!await ask('「' + p.name + '」を読み込みますか？', h('div', {}, h('p', {}, `${KIND[p.type]}です。マイクラ ${p.mc}、${LN[p.loader]}、MODなど ${p.count}個。新しい構成として作ります。`),
    p.todo.length > 0 && h('p', { class: 'notice gap' }, `このZIPにはMOD本体が入っていません。設定だけを先に入れ、${p.todo.length}個のMODは次の画面でそろえます。`),
    p.unknown.length > 0 && h('p', { class: 'warn' }, '配布元を確認できないMODが直接入っています。渡してくれた人を信頼できるときだけ進めてください：' + some(p.unknown)),
    h('p', { class: 'sub gap' }, 'MODはパソコン上で動くプログラムです。知らない人のファイルは読み込まないでください。')), '読み込む')) return;
  await startJob('import', f, true, r => { openInst(r.id, 'mods'); toast('「' + r.name + '」を' + (r.todo.length ? '作りました。残りのMODをそろえてください' : '導入しました')) });
}
addEventListener('dragover', e => { e.preventDefault(); document.body.classList.add('drop') });
addEventListener('dragleave', e => { if (!e.relatedTarget) document.body.classList.remove('drop') });
addEventListener('drop', e => {
  e.preventDefault(); document.body.classList.remove('drop');
  const fs = [...e.dataTransfer.files];
  if (!fs.length) return;
  if (document.querySelector('dialog[open]')) return toast('先に、開いている小窓を閉じてください');
  openFiles(fs);
});
// ---- アプリの更新 ----
$('#update').onclick = run(async () => {
  const s = await api('status'), d = dialog(), out = h('div', { role: 'status' }, h('p', {}, '新しい版を確認しています')), row = h('div', { class: 'row' });
  const close = (c, t) => h('button', { class: c, onclick: () => d.close() }, t);
  row.append(close('', '閉じる'));
  d.append(h('h2', {}, 'アプリを更新'), h('p', { class: 'sub' }, `今の版：${s.version}`), out, row);
  d.showModal();
  let u;
  try { u = await api('update') } catch (e) { out.replaceChildren(h('p', { class: 'warn' }, e.message)); return }
  if (!u.version) { out.replaceChildren(h('p', { class: 'notice gap' }, '最新の版です')); return }
  out.replaceChildren(h('p', { class: 'notice gap' }, `新しい版（${u.version}）があります`),
    h('p', {}, '「更新する」を押すと、新しい版に入れ替えて、この画面のまま開き直します。構成とワールドはそのまま残ります。'),
    wish.size > 0 ? h('p', { class: 'sub gap' }, 'まだ導入していないMODの選択は消えます。') : '');
  row.replaceChildren(h('button', { onclick: run(() => api('open', { text: u.url })) }, '配布ページを開く'), close('', 'あとで'),
    h('button', { class: 'primary', onclick: run(async () => {
      if (busy) throw Error('ほかの導入が終わってから試してください');
      d.close(); updating = true;
      try { await startJob('selfupdate', {}, false, v => reopen(s.boot, v.version)) } catch (e) { updating = false; throw e }
    }) }, '更新する'));
});
// reopen は、新しい版が同じ宛先で答え始めるのを待ってから、画面を読み込み直します。
async function reopen(boot, version) {
  const d = dialog(); d.addEventListener('cancel', e => e.preventDefault());
  d.append(h('h2', {}, '新しい版で開き直しています'), h('p', {}, 'このまま少しお待ちください。'), h('progress', {})); d.showModal();
  for (let i = 0; i < 60; i++) {
    await new Promise(r => setTimeout(r, 500));
    try {
      if ((await api('status')).boot !== boot) { try { sessionStorage.updated = version } catch {} location.reload(); return }
    } catch {}
  }
  d.replaceChildren(h('h2', {}, '更新は終わりました'), h('p', {}, 'この画面を閉じて、もう一度起動してください'));
}
// ---- このアプリについて ----
$('#about').onclick = run(async () => {
  const i = await api('about'), page = 'https://github.com/' + i.repo, d = dialog();
  d.append(h('h2', {}, 'モドピタ'), h('p', {}, `バージョン ${i.version}（試作版）`), h('p', {}, '作者：' + i.author),
    i.contact ? h('p', {}, '連絡先：' + i.contact) : '',
    h('p', { class: 'sub gap' }, 'ライセンスはGPL-3.0です。自由に使えますが、動作の保証はありません。'),
    i.repo ? h('p', { class: 'more' }, h('button', { onclick: () => { d.close(); $('#update').click() } }, 'アプリを更新'), ' ', h('button', { onclick: run(() => api('open', { text: page })) }, '配布ページとソースコードを開く')) : '',
    h('h3', { class: 'gap' }, '情報の扱い'), h('p', { class: 'sub' }, 'このアプリは、利用者の情報を集めません。MODを探すときや入れるときに、配布サイトと直接通信します。'),
    h('h3', { class: 'gap' }, 'アプリの消し方'), h('p', { class: 'sub' }, '構成をすべて片付けてからアプリを閉じ、ModPita.exe と次のフォルダーを削除してください。ワールドも消えるので、残したいものは先に写してください。'), h('p', { class: 'path' }, raw(i.data)),
    h('div', { class: 'row' }, h('button', { class: 'primary', onclick: () => d.close() }, '閉じる')));
  d.showModal();
});
$('#new').onclick = showNew;
$('#import').onclick = () => pick('.mrpack,.zip', false, f => openFiles(f, true));
// 言語は、選んだものがあればそれを、なければパソコンの言語を使います。
const redraw = () => { trStatic($('#side')); document.title = tr('モドピタ'); $('#side').setAttribute('aria-label', tr('自分の構成')); $('#lang').setAttribute('aria-label', tr('言語')); $('#lang').value = LANG };
$('#lang').append(...Object.entries(LANGS).map(([k, v]) => { const o = document.createElement('option'); o.value = k; o.textContent = v; return o }));
$('#lang').onchange = run(async () => {
  if (busy) { $('#lang').value = LANG; throw Error('ほかの導入が終わってから試してください') }
  const l = $('#lang').value;
  await loadLang(l); await loadDesc(); redraw();
  if (view.kind === 'inst') { await refresh(); drawInst() } else showNew();
  await api('setlang', { text: l });
  AT.on = AT.want; if (AT.on) startAuto(); else say('');
});
run(async () => {
  let l = '';
  try { const s = await api('status'); l = s.lang; AT.on = AT.want = s.auto } finally {
    await loadLang(l || navigator.language.slice(0, 2)); await loadDesc(); redraw();
  }
  events(); showNew();
  try { if (sessionStorage.updated) { toast(`${sessionStorage.updated} に更新しました`); delete sessionStorage.updated } } catch {}
  if (AT.on) startAuto();
})();
