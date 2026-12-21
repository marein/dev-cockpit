package assistant

import (
	"unicode"
	"unicode/utf8"
)

const MaxSlashSkillNameRunes = 128

func ParseSlashSkill(prompt string) (name, rest string, ok bool) {
	if len(prompt) < 2 || prompt[0] != '/' {
		return "", "", false
	}
	end := len(prompt)
	for i, r := range prompt[1:] {
		if unicode.IsSpace(r) {
			end = 1 + i
			break
		}
	}
	token := prompt[1:end]
	if !ValidSlashSkillName(token) {
		return "", "", false
	}
	return token, prompt[end:], true
}

func ValidSlashSkillName(name string) bool {
	if name == "" || !utf8.ValidString(name) {
		return false
	}
	count := 0
	for _, r := range name {
		count++
		if count > MaxSlashSkillNameRunes {
			return false
		}
		if r == '/' || r == '\\' || unicode.IsSpace(r) || unicode.IsControl(r) || unicode.In(r, unicode.Cf) || !unicode.IsPrint(r) {
			return false
		}
	}
	return true
}
