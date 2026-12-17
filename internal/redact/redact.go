// Package redact masks credentials in text before it is logged, written to a project file or shown to a browser.
package redact

import "regexp"

var (
	secretVal  = regexp.MustCompile(`(?i)((?:key|token|secret|passw(?:or)?d|auth)\w*["']?\s*[=:]\s*)("[^"]*"|'[^']*'|\S+)`)
	bearerVal  = regexp.MustCompile(`(?i)\b(bearer|basic)\s+[^\s"']+`)
	urlUserinf = regexp.MustCompile(`(\w+://)[^/\s@]+@`)
	// bareSecretRe: credentials that appear on their own (a cat of a key file, a printed token), which Redact only
	// catches after a key= or Bearer. Transcripts show raw tool output, so they get this extra pass.
	bareSecretRe = regexp.MustCompile(`-----BEGIN [A-Z ]*PRIVATE KEY-----[\s\S]*?(?:-----END [A-Z ]*PRIVATE KEY-----|$)|\b(?:gh[pousr]_[A-Za-z0-9]{20,}|github_pat_[A-Za-z0-9_]{20,}|sk-[A-Za-z0-9_-]{16,}|AKIA[0-9A-Z]{16}|xox[abprs]-[A-Za-z0-9-]{10,}|eyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,})`)
)

// Redact is best-effort: unusual formats can slip through.
func Redact(s string) string {
	s = bearerVal.ReplaceAllString(s, "${1} [redacted]")
	s = urlUserinf.ReplaceAllString(s, "${1}[redacted]@")
	return secretVal.ReplaceAllString(s, "${1}[redacted]")
}

// RedactBare is Redact plus bareSecretRe: for text shown to a browser.
func RedactBare(s string) string { return bareSecretRe.ReplaceAllString(Redact(s), "[redacted]") }
