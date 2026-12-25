package main

import "fmt"

type Node struct{ children []Node }

func build(depth int) Node {
	if depth == 0 {
		return Node{}
	}
	return Node{[]Node{build(depth - 1), build(depth - 1)}}
}

func count(n Node) int {
	total := 1
	for _, c := range n.children {
		total += count(c)
	}
	return total
}

func main() {
	keep := build(16)
	total := 0
	for i := 0; i < 40; i++ {
		total += count(build(14))
	}
	fmt.Println(total, count(keep))
}
