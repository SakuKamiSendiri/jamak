def main():
    best = 0
    longest = 0
    for start in range(1, 1000000):
        n = start
        steps = 1
        while n != 1:
            if n % 2 == 0:
                n = n // 2
            else:
                n = 3 * n + 1
            steps += 1
        if steps > longest:
            longest = steps
            best = start
    print(best, longest)

main()
