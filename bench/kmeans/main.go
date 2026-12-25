package main

import "fmt"

func main() {
	n, size, k := 100000, 8, 10
	points := [][]float64{}
	seed := 1
	for i := 0; i < n; i++ {
		p := []float64{}
		for j := 0; j < size; j++ {
			seed = (seed*1103515245 + 12345) % 2147483648
			p = append(p, float64(seed)/2147483648)
		}
		points = append(points, p)
	}
	centers := [][]float64{}
	for i := 0; i < k; i++ {
		centers = append(centers, append([]float64{}, points[i]...))
	}
	groups := make([]int, n)
	for step := 0; step < 10; step++ {
		sums := make([][]float64, k)
		for g := range sums {
			sums[g] = make([]float64, size)
		}
		counts := make([]int, k)
		for i := 0; i < n; i++ {
			p := points[i]
			best, low := 0, 1e300
			for g := 0; g < k; g++ {
				c := centers[g]
				d := 0.0
				for j := 0; j < size; j++ {
					x := p[j] - c[j]
					d += x * x
				}
				if d < low {
					best, low = g, d
				}
			}
			groups[i] = best
			counts[best]++
			s := sums[best]
			for j := 0; j < size; j++ {
				s[j] += p[j]
			}
		}
		for g := 0; g < k; g++ {
			for j := 0; j < size; j++ {
				centers[g][j] = sums[g][j] / float64(max(counts[g], 1))
			}
		}
	}
	total := 0
	for _, g := range groups {
		total += g
	}
	fmt.Println(total, centers[0][0], centers[9][7])
}
