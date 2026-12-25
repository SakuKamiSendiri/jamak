"""Versi NumPy, tidak ikut run.py karena butuh package."""
import time
import numpy as np

n, size, k = 100000, 8, 10
values, seed = [], 1
for _ in range(n * size):
    seed = (seed * 1103515245 + 12345) % 2147483648
    values.append(seed / 2147483648)
points = np.array(values).reshape(n, size)
start = time.perf_counter()
centers = points[:k].copy()
for _ in range(10):
    d = np.stack([((points - c) ** 2).sum(1) for c in centers])
    groups = d.argmin(0)
    for g in range(k):
        centers[g] = points[groups == g].sum(0) / max((groups == g).sum(), 1)
print(groups.sum(), centers[0][0], centers[9][7], f"{time.perf_counter() - start:.3f}s tanpa pembuatan data")
