package model

import (
	"fmt"
	"strings"
	"testing"
)

// pullSecretText は、テストで送る password。出力に混ざらないことを確かめるのに使う。
const pullSecretText = "pull-canary-9f3a" //nolint:gosec // テストの目印の値

// withPull は、image_pull_auth を足した入力を返す。
func withPull(username, password string) SpecInput {
	input := richSpecInput()
	input.ImagePullAuth = &ImagePullAuthInput{Username: username, Password: plain(password)}
	return input
}

// TestNewSpec_PullAuth は、image_pull_auth の確認を確かめる。
func TestNewSpec_PullAuth(test *testing.T) {
	cases := []struct {
		name     string
		username string
		password string
		field    string // 空なら受け付ける
	}{
		{"受け付ける", "user", pullSecretText, ""},
		{"数 KiB の password(JWT)", "_token", strings.Repeat("a", 8<<10), ""},
		{"password の上限", "u", strings.Repeat("a", maxPullPasswordBytes), ""},
		{"password が長すぎる", "u", strings.Repeat("a", maxPullPasswordBytes+1), "spec.image_pull_auth.password"},
		{"password が空", "u", "", "spec.image_pull_auth.password"},
		{"password の NUL", "u", "a\x00", "spec.image_pull_auth.password"},
		{"username が空", "", "p", "spec.image_pull_auth.username"},
		{"username の :", "a:b", "p", "spec.image_pull_auth.username"},
		{"username の改行", "a\nb", "p", "spec.image_pull_auth.username"},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			_, err := NewSpec("spec", withPull(testCase.username, testCase.password), testLimits())
			if testCase.field == "" && err != nil {
				test.Errorf("受け付けるはずが %v でした", err)
			}
			if testCase.field != "" && !hasField(problemFields(err), testCase.field) {
				test.Errorf("%s で断るはずが %v でした", testCase.field, err)
			}
		})
	}
}

// TestSpec_PullAuthRecord は、password を暗号化して保存し、復号して戻せて、比べられることと、平文が出ないことを確かめる。
func TestSpec_PullAuthRecord(test *testing.T) {
	cipher := openerCipher(test, 1)
	original := publishedSpec(test, withPull("user", pullSecretText), compareDigest)
	record, err := original.Record("wl-1", cipher.Seal)
	if err != nil {
		test.Fatal(err)
	}
	stored := record.ImagePullAuth
	if stored == nil || stored.Username != "user" || stored.Ciphertext == "" || stored.KeyID == "" {
		test.Fatalf("暗号化して保存するはずが %+v でした", stored)
	}
	if printed := fmt.Sprintf("%+v %+v %+v %v", record, *stored, original, original.PullAuth()); strings.Contains(printed, pullSecretText) {
		test.Error("出力に password が出ています")
	}
	restored, err := RestoreSpecWithSecrets(record, cipher.Open)
	if err != nil || !restored.SameContent(original) || restored.PullAuth().Password.Reveal() != pullSecretText {
		test.Errorf("復号して戻すと同じ中身のはずが %v でした", err)
	}
	if !RestoreSpec(record).SameNonSecret(original) {
		test.Error("秘密を除いた比較では同じはずです")
	}
	// 別の username の場所に写した暗号文は復号できない
	moved := record
	movedAuth := *stored
	movedAuth.Username = "other"
	moved.ImagePullAuth = &movedAuth
	if _, err := RestoreSpecWithSecrets(moved, cipher.Open); err == nil {
		test.Error("別の場所の暗号文は復号できないはずです")
	}
	for name, input := range map[string]SpecInput{
		"password が違う": withPull("user", "other"),
		"username が違う": withPull("other", pullSecretText),
		"指定が無い":        richSpecInput(),
	} {
		other := publishedSpec(test, input, compareDigest)
		if original.SameContent(other) || other.SameContent(original) {
			test.Errorf("%s ときは違う中身のはずです", name)
		}
	}
}
