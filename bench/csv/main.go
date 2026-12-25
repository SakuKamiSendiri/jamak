package main

import (
	"bufio"
	"encoding/csv"
	"fmt"
	"io"
	"os"
	"sort"
	"strconv"
)

type summary struct {
	rows  int
	total float64
}

func main() {
	f, err := os.Open(os.Args[1])
	if err != nil {
		panic(err)
	}
	r := csv.NewReader(bufio.NewReaderSize(f, 1<<18))
	r.ReuseRecord = true
	r.Read()
	result := map[string]summary{}
	for {
		row, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			panic(err)
		}
		q, err := strconv.Atoi(row[3])
		if err != nil {
			panic(err)
		}
		p, err := strconv.ParseFloat(row[4], 64)
		if err != nil {
			panic(err)
		}
		s := result[row[1]]
		s.rows++
		s.total += float64(q) * p
		result[row[1]] = s
	}
	var cities []string
	for c := range result {
		cities = append(cities, c)
	}
	sort.Strings(cities)
	for _, c := range cities {
		fmt.Println(c, result[c].rows, result[c].total)
	}
}
