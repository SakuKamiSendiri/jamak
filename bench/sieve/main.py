def main():
    n = 10000000
    prime = [True] * (n + 1)
    i = 2
    while i * i <= n:
        if prime[i]:
            for j in range(i * i, n + 1, i):
                prime[j] = False
        i += 1
    count = 0
    for i2 in range(2, n + 1):
        if prime[i2]:
            count += 1
    print(count)

main()
