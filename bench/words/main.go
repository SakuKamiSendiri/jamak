package main

import (
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"
)

func main() {
	total, longest := 0, ""
	for i := 0; i < 300000; i++ {
		line := "row " + strconv.Itoa(i) + ", name" + strconv.Itoa(i%100) + " ,Value"
		for _, part := range strings.Split(line, ",") {
			word := strings.ToLower(strings.TrimSpace(part))
			total += utf8.RuneCountInString(word)
			if utf8.RuneCountInString(word) > utf8.RuneCountInString(longest) {
				longest = word
			}
		}
	}
	fmt.Println(total, longest)
}
