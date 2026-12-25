def main():
    n, size, k = 100000, 8, 10
    points = []
    seed = 1
    for _ in range(n):
        p = []
        for _ in range(size):
            seed = (seed * 1103515245 + 12345) % 2147483648
            p.append(seed / 2147483648)
        points.append(p)
    centers = [points[i].copy() for i in range(k)]

    groups = [0] * n
    for _ in range(10):
        sums = [[0.0] * size for _ in range(k)]
        counts = [0] * k
        for i in range(n):
            p = points[i]
            best, low = 0, 1e300
            for g in range(k):
                c = centers[g]
                d = 0.0
                for j in range(size):
                    x = p[j] - c[j]
                    d += x * x
                if d < low:
                    best, low = g, d
            groups[i] = best
            counts[best] += 1
            s = sums[best]
            for j in range(size):
                s[j] += p[j]
        for g in range(k):
            for j in range(size):
                centers[g][j] = sums[g][j] / max(counts[g], 1)
    print(sum(groups), centers[0][0], centers[9][7])

main()
