class Node:
    __slots__ = ("children",)

    def __init__(self, children):
        self.children = children

def make(depth):
    if depth == 0:
        return Node([])
    return Node([make(depth - 1), make(depth - 1)])

def count(n):
    total = 1
    for c in n.children:
        total += count(c)
    return total

def main():
    keep = make(16)
    total = 0
    for _ in range(40):
        total += count(make(14))
    print(total, count(keep))

main()
