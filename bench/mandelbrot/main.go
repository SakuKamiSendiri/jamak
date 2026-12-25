package main

import "fmt"

func main() {
	size, inside := 600, 0
	for row := 0; row < size; row++ {
		for col := 0; col < size; col++ {
			cr := 3.0*float64(col)/float64(size) - 2.0
			ci := 2.0*float64(row)/float64(size) - 1.0
			x, y, i := 0.0, 0.0, 0
			for i < 100 && x*x+y*y <= 4.0 {
				t := x*x - y*y + cr
				y = 2.0*x*y + ci
				x = t
				i++
			}
			if i == 100 {
				inside++
			}
		}
	}
	fmt.Println(inside)
}
