// Package gameini shares Palworld's OptionSettings grammar between the
// editor, the native installer and the game container.
package gameini

import (
	"errors"
	"fmt"
	"maps"
	"math"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

const marker = "OptionSettings=("
const emptyDocument = "[/Script/Pal.PalGameWorldSettings]\n" + marker + ")\n"

type Document struct {
	head, tail string
	order      []string
	Values     map[string]string
}

// Parse one balanced OptionSettings list. A comma in a quoted string or
// nested tuple must never introduce a second setting.
func Parse(text string) (*Document, error) {
	if strings.TrimSpace(text) == "" {
		text = emptyDocument
	}
	start := strings.Index(text, marker)
	if start < 0 {
		return nil, errors.New("配置文件缺少 OptionSettings")
	}
	start += len(marker)
	doc := &Document{head: text[:start], Values: make(map[string]string)}
	depth := 0
	var quote byte
	for i := start; i < len(text); i++ {
		c := text[i]
		if quote != 0 {
			if c == '\\' {
				i++
			} else if c == quote {
				quote = 0
			}
			continue
		}
		switch c {
		case '"', '\'':
			quote = c
		case '(':
			depth++
		case ',', ')':
			if depth > 0 {
				if c == ')' {
					depth--
				}
				continue
			}
			entry := strings.TrimSpace(text[start:i])
			if entry != "" {
				key, value, found := strings.Cut(entry, "=")
				if !found || strings.TrimSpace(key) == "" {
					return nil, errors.New("OptionSettings 包含无效配置项")
				}
				doc.Set(strings.TrimSpace(key), strings.TrimSpace(value))
			}
			if c == ')' {
				doc.tail = text[i:]
				return doc, nil
			}
			start = i + 1
		}
	}
	return nil, errors.New("OptionSettings 引号或括号未闭合")
}

func (d *Document) Set(key, value string) {
	if _, ok := d.Values[key]; !ok {
		d.order = append(d.order, key)
	}
	d.Values[key] = value
}

func (d *Document) Populate(defaults *Document) {
	for _, key := range defaults.order {
		if _, ok := d.Values[key]; !ok {
			d.Set(key, defaults.Values[key])
		}
	}
}

func (d *Document) String() string {
	var b strings.Builder
	b.WriteString(d.head)
	for i, key := range d.order {
		if i != 0 {
			b.WriteByte(',')
		}
		b.WriteString(key)
		b.WriteByte('=')
		b.WriteString(d.Values[key])
	}
	b.WriteString(d.tail)
	return b.String()
}

func (d *Document) Public() map[string]string {
	values := maps.Clone(d.Values)
	for key := range managed {
		delete(values, key)
	}
	return values
}

func Unquote(s string) string {
	if len(s) < 2 || s[0] != '"' || s[len(s)-1] != '"' {
		return s
	}
	var b strings.Builder
	for i := 1; i < len(s)-1; i++ {
		if s[i] == '\\' && i < len(s)-2 {
			i++
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

func Quote(s string) (string, error) {
	if strings.IndexFunc(s, func(r rune) bool { return r < 32 }) >= 0 {
		return "", errors.New("字符串配置不能包含换行或控制字符")
	}
	if utf8.RuneCountInString(s) > 512 {
		return "", errors.New("字符串配置不能超过 512 个字符")
	}
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) + `"`, nil
}

// Game arrays are Unreal tuples, not a single comma-separated string.
// Accept both form input and the literal notation returned by GET /api/config.
func encodeList(key, text string) (string, error) {
	text = strings.TrimSpace(Unquote(strings.TrimSpace(text)))
	if strings.HasPrefix(text, "(") && strings.HasSuffix(text, ")") {
		text = strings.TrimSpace(text[1 : len(text)-1])
	}
	if text == "" {
		if key == "DenyTechnologyList" {
			return "", nil
		}
		return "", errors.New("请至少保留一个可连接的平台")
	}
	var values []string
	seen := make(map[string]bool)
	for raw := range strings.SplitSeq(text, ",") {
		item := strings.TrimSpace(Unquote(strings.TrimSpace(raw)))
		if item == "" || strings.ContainsAny(item, "(),=\"'\\\r\n") {
			return "", fmt.Errorf("%s 包含无效列表项", labels[key])
		}
		if key == "CrossplayPlatforms" {
			switch item {
			case "Steam", "Xbox", "PS5", "Mac":
			default:
				return "", errors.New("支持的平台为 Steam、Xbox、PS5 和 Mac")
			}
		} else {
			quoted, err := Quote(item)
			if err != nil {
				return "", err
			}
			item = quoted
		}
		if !seen[item] {
			seen[item] = true
			values = append(values, item)
		}
	}
	return "(" + strings.Join(values, ",") + ")", nil
}

func encode(key string, value any) (string, error) {
	label := labels[key]
	if label == "" {
		label = key
	}
	if managed[key] {
		return "", fmt.Errorf("%s 由部署配置管理，不能在面板中修改", label)
	}
	var text string
	switch v := value.(type) {
	case string:
		text = v
	case float64:
		text = strconv.FormatFloat(v, 'g', -1, 64)
	case bool:
		if v {
			text = "True"
		} else {
			text = "False"
		}
	default:
		return "", fmt.Errorf("%s 必须是字符串、布尔值或数字", label)
	}
	if key == "DenyTechnologyList" || key == "CrossplayPlatforms" {
		return encodeList(key, text)
	}
	if stringsOnly[key] {
		value := Unquote(text)
		if key == "BanListURL" && value != "" {
			u, err := url.Parse(value)
			if err != nil || u.Hostname() == "" || (u.Scheme != "https" && u.Scheme != "http") {
				return "", errors.New("封禁名单地址需使用 HTTP 或 HTTPS，也可以留空")
			}
		}
		return Quote(value)
	}
	text = strings.TrimSpace(text)
	if bounds, ok := ranges[key]; ok {
		number, err := strconv.ParseFloat(text, 64)
		if err != nil || math.IsNaN(number) || math.IsInf(number, 0) || strings.ContainsAny(text, "_xX") {
			return "", fmt.Errorf("%s 必须是有限数字", label)
		}
		if bounds.integer && math.Trunc(number) != number {
			return "", fmt.Errorf("%s 必须是整数", label)
		}
		if number < bounds.low || number > bounds.high {
			return "", fmt.Errorf("%s 必须在 %g 到 %g 之间", label, bounds.low, bounds.high)
		}
	} else if booleans[key] {
		if text != "True" && text != "False" {
			return "", fmt.Errorf("%s 必须是 True 或 False", label)
		}
	} else if valid, ok := choices[key]; ok {
		if !slices.Contains(valid, text) {
			return "", fmt.Errorf("%s 必须是以下值之一：%s", label, strings.Join(valid, ", "))
		}
	} else {
		return "", fmt.Errorf("不支持修改配置项：%s", key)
	}
	return text, nil
}

func (d *Document) Apply(changes map[string]any) ([]string, error) {
	var invalid []string
	changed := []string{}
	encoded := make(map[string]string)
	for _, key := range slices.Sorted(maps.Keys(changes)) {
		value, err := encode(key, changes[key])
		if err != nil {
			invalid = append(invalid, err.Error())
			if len(invalid) == 5 {
				break
			}
			continue
		}
		if old, ok := d.Values[key]; !ok || old != value {
			changed = append(changed, key)
			encoded[key] = value
		}
	}
	if len(invalid) > 0 {
		return nil, errors.New(strings.Join(invalid, "；"))
	}
	for _, key := range changed {
		d.Set(key, encoded[key])
	}
	return changed, nil
}
