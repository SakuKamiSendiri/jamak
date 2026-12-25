"""Membuat CSV penjualan. Pakai: python3 make.py <file> <jumlah MB>"""
import random, sys

r = random.Random(1)
cities = ["Denpasar", "Ubud", "Singaraja", "Kuta", "Negara", "Gianyar", "Bangli", "Amlapura"]
items = ["Kopi Kintamani", "Beras Merah", "Garam Amed", "Kain Endek"]
block = "".join(
    f"2026-{r.randint(1, 12):02}-{r.randint(1, 28):02},{r.choice(cities)},{r.choice(items)},{r.randint(1, 99)},{r.randint(1000, 99999) / 100}\n"
    for _ in range(200000)
)
with open(sys.argv[1], "w") as f:
    f.write("date,city,item,quantity,price\n")
    for _ in range(max(1, int(sys.argv[2]) * 10**6 // len(block))):
        f.write(block)
