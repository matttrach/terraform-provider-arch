// Copyright matttrach 2026

package ir

import (
	"regexp"
	"strings"
)

// snakeCase matches lower snake_case names that start with a letter, such as payment_id or line2.
var snakeCase = regexp.MustCompile(`^[a-z][a-z0-9]*(_[a-z0-9]+)*$`)

// IsSnakeCase reports whether name is a lower snake_case name that starts with a letter.
// Only such names are turned into generated identifiers.
func IsSnakeCase(name string) bool {
	return snakeCase.MatchString(name)
}

// goInitialisms are the words Go spells in upper case, as golint does.
var goInitialisms = map[string]bool{
	"acl": true, "api": true, "ascii": true, "cpu": true, "css": true, "dns": true, "eof": true,
	"guid": true, "html": true, "http": true, "https": true, "id": true, "ip": true, "json": true,
	"lhs": true, "qps": true, "ram": true, "rhs": true, "rpc": true, "sla": true, "smtp": true,
	"sql": true, "ssh": true, "tcp": true, "tls": true, "ttl": true, "udp": true, "ui": true,
	"uid": true, "uuid": true, "uri": true, "url": true, "utf8": true, "vm": true, "xml": true,
	"xmpp": true, "xsrf": true, "xss": true,
}

// GoName turns a snake_case name into an exported Go identifier: payment_id becomes PaymentID.
func GoName(snake string) string {
	parts := strings.Split(snake, "_")
	for i, p := range parts {
		if goInitialisms[p] {
			parts[i] = strings.ToUpper(p)
		} else {
			parts[i] = upperFirst(p)
		}
	}
	return strings.Join(parts, "")
}

// TSName turns a snake_case name into a lower camelCase TypeScript identifier: payment_id
// becomes paymentId.
func TSName(snake string) string {
	parts := strings.Split(snake, "_")
	for i := 1; i < len(parts); i++ {
		parts[i] = upperFirst(parts[i])
	}
	return strings.Join(parts, "")
}

func upperFirst(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}
