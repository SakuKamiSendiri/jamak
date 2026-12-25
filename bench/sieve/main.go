package main

import "fmt"

func main() {
	n := 10000000
	prime := make([]bool, n+1)
	for i := range prime {
		prime[i] = true
	}
	for i := 2; i*i <= n; i++ {
		if prime[i] {
			for j := i * i; j <= n; j += i {
				prime[j] = false
			}
		}
	}
	count := 0
	for i := 2; i <= n; i++ {
		if prime[i] {
			count++
		}
	}
	fmt.Println(count)
}
