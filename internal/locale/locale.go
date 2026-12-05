package locale

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"
)

type Language string

const (
	English Language = "en"
	Chinese Language = "zh-CN"
)

// Parse accepts language tags and locale names such as zh_CN.UTF-8.
func Parse(value string) Language {
	value = strings.ToLower(strings.TrimSpace(value))
	value, _, _ = strings.Cut(value, ".")
	value, _, _ = strings.Cut(value, "@")
	value, _, _ = strings.Cut(strings.ReplaceAll(value, "_", "-"), "-")
	switch value {
	case "zh":
		return Chinese
	case "en", "c", "posix":
		return English
	default:
		return ""
	}
}

// Environment reads the application override, then the first set message locale.
// An empty result lets the caller choose its default.
func Environment() Language {
	if language := Parse(os.Getenv("TS_INSPECTOR_LANG")); language != "" {
		return language
	}
	for _, name := range [...]string{"LC_ALL", "LC_MESSAGES", "LANG"} {
		if value := strings.TrimSpace(os.Getenv(name)); value != "" {
			return Parse(value)
		}
	}
	return ""
}

func (language Language) Text(english, chinese string) string {
	if language == Chinese && chinese != "" {
		return chinese
	}
	return english
}

type translatedError struct {
	english string
	chinese string
	cause   error
}

func (e *translatedError) Error() string { return e.english }
func (e *translatedError) Unwrap() error { return e.cause }

func NewError(english, chinese string) error {
	return &translatedError{english: english, chinese: chinese}
}

func Errorf(english, chinese string, args ...any) error {
	return NewError(fmt.Sprintf(english, args...), fmt.Sprintf(chinese, args...))
}

func WrapError(err error, english, chinese string) error {
	return &translatedError{english + ": " + err.Error(), chinese + "：" + Chinese.ErrorText(err), err}
}

// ErrorText renders application errors while retaining system error details.
func (language Language) ErrorText(err error) string {
	if language != Chinese {
		return err.Error()
	}
	var translated *translatedError
	switch {
	case errors.As(err, &translated):
		return language.Text(translated.english, translated.chinese)
	case errors.Is(err, context.Canceled):
		return "分析已取消"
	case errors.Is(err, fs.ErrNotExist):
		return "文件不存在 · " + err.Error()
	case errors.Is(err, fs.ErrPermission):
		return "没有访问权限 · " + err.Error()
	default:
		return err.Error()
	}
}
