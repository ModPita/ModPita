package core

import "testing"

// 言語と自動翻訳の設定が、互いを消さないことを確かめます。
func TestPrefsKeepEachOther(t *testing.T) {
	a := &App{Data: t.TempDir()}
	if a.Lang() != "" || !a.Auto() {
		t.Fatal("最初は、言語は未選択で翻訳はオンのはず")
	}
	if a.SetAuto(false) != nil || a.Lang() != "" || a.SetLang("ko") != nil || a.Auto() || a.Lang() != "ko" {
		t.Fatal("設定が消えた")
	}
	if a.SetAuto(true) != nil || !a.Auto() || a.Lang() != "ko" {
		t.Fatal("オンに戻せない")
	}
}
