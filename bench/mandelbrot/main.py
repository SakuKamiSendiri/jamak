def main():
    size = 600
    inside = 0
    for row in range(size):
        for col in range(size):
            cr = 3.0 * col / size - 2.0
            ci = 2.0 * row / size - 1.0
            x = 0.0
            y = 0.0
            i = 0
            while i < 100 and x * x + y * y <= 4.0:
                t = x * x - y * y + cr
                y = 2.0 * x * y + ci
                x = t
                i += 1
            if i == 100:
                inside += 1
    print(inside)

main()
