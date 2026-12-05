package locale

import "testing"

func TestEnvironment(t *testing.T) {
	tests := []struct {
		name, override, all, messages, lang string
		want                                Language
	}{
		{"application override", "zh-CN", "en_US.UTF-8", "en", "en", Chinese},
		{"all overrides messages", "", "C.UTF-8", "zh_CN.UTF-8", "zh", English},
		{"messages override lang", "", "", "zh_CN.UTF-8", "en", Chinese},
		{"lang with modifier", "", "", "", "en_GB.UTF-8@euro", English},
		{"unsupported all overrides lang", "", "fr_FR.UTF-8", "zh", "zh", ""},
		{"unset", "", "", "", "", ""},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Setenv("TS_INSPECTOR_LANG", test.override)
			t.Setenv("LC_ALL", test.all)
			t.Setenv("LC_MESSAGES", test.messages)
			t.Setenv("LANG", test.lang)
			if got := Environment(); got != test.want {
				t.Fatalf("Environment() = %q, want %q", got, test.want)
			}
		})
	}
}
