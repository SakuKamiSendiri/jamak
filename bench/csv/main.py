import csv, sys

def main():
    result = {}
    with open(sys.argv[1], newline="", encoding="utf-8") as f:
        rows = csv.reader(f)
        next(rows)
        for row in rows:
            s = result.get(row[1])
            if s is None:
                s = result[row[1]] = [0, 0.0]
            s[0] += 1
            s[1] += int(row[3]) * float(row[4])
    for city in sorted(result):
        print(city, *result[city])

main()
