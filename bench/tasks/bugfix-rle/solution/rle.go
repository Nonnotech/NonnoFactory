// Package rle implements run-length encoding of text.
package rle

import (
	"fmt"
	"strconv"
	"strings"
)

// Encode replaces each run of a repeated character with its length followed
// by the character: "aaabcc" becomes "3a1b2c". A run longer than nine is
// written as several runs of at most nine.
func Encode(s string) string {
	var b strings.Builder
	runes := []rune(s)
	for i := 0; i < len(runes); {
		j := i
		for j < len(runes) && runes[j] == runes[i] && j-i < 9 {
			j++
		}
		b.WriteString(strconv.Itoa(j - i))
		b.WriteRune(runes[i])
		i = j
	}
	return b.String()
}

// Decode reverses Encode. Every run is one count digit followed by one
// character.
func Decode(s string) (string, error) {
	var b strings.Builder
	runes := []rune(s)
	for i := 0; i < len(runes); i += 2 {
		if i+1 >= len(runes) {
			return "", fmt.Errorf("rle: truncated input")
		}
		n, err := strconv.Atoi(string(runes[i]))
		if err != nil || n < 1 {
			return "", fmt.Errorf("rle: bad count %q", string(runes[i]))
		}
		b.WriteString(strings.Repeat(string(runes[i+1]), n))
	}
	return b.String(), nil
}
