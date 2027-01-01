'use strict';
// 画面の文字はすべて日本語で書き、表示する直前に lang/言語.json で置き換えます。
// キーの {} には何でも入り、訳文の {0} {1} に順番に入ります。
// 言語を足すときは、lang に翻訳ファイルを置き、LANGS に1行加えます。
const LANGS = { ja: '日本語', en: 'English', ko: '한국어', zh: '中文（简体）' };
const JP = /[ぁ-んァ-ヶ一-龠「」（）　、]/;
let LANG = 'ja', exact = {}, patterns = [], memo = new Map();
const sep = () => LANG === 'en' || LANG === 'ko' ? ', ' : '、';

async function loadLang(l) {
  if (!LANGS[l]) l = 'en';
  const d = l === 'ja' ? {} : await (await fetch('/lang/' + l + '.json')).json();
  LANG = l; exact = d; memo = new Map();
  patterns = Object.keys(d).filter(k => k.includes('{}'))
    .sort((a, b) => b.replaceAll('{}', '').length - a.replaceAll('{}', '').length)
    .map(k => [new RegExp('^' + k.split('{}').map(x => x.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')).join('([\\s\\S]*?)') + '$'), d[k]]);
  document.documentElement.lang = l === 'zh' ? 'zh-CN' : l;
}
function tr(s) {
  if (LANG === 'ja' || typeof s !== 'string' || !(JP.test(s) || Object.hasOwn(exact, s))) return s;
  if (memo.has(s)) return memo.get(s);
  const out = look(s);
  if (memo.size > 5000) memo.clear();
  memo.set(s, out);
  return out;
}
function look(s) {
  if (Object.hasOwn(exact, s)) return exact[s];
  for (const [re, to] of patterns) {
    const m = s.match(re);
    if (m) return to.replace(/\{(\d)\}/g, (_, n) => tr(m[+n + 1]));
  }
  return s.replaceAll('、', sep()).replaceAll(' または ', ' / ');
}
// raw は、MODの名前や説明など、訳さずそのまま出す文字に使います。
const raw = s => document.createTextNode(s ?? '');
function trStatic(root) {
  const w = document.createTreeWalker(root, NodeFilter.SHOW_TEXT);
  while (w.nextNode()) {
    const n = w.currentNode;
    if (n.ja === undefined) n.ja = n.data;
    n.data = n.ja.replace(n.ja.trim(), () => tr(n.ja.trim()));
  }
}
