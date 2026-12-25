def main():
    total = 0
    longest = ""
    for i in range(300000):
        line = "row " + str(i) + ", name" + str(i % 100) + " ,Value"
        for part in line.split(","):
            word = part.strip().lower()
            total += len(word)
            if len(word) > len(longest):
                longest = word
    print(total, longest)

main()
