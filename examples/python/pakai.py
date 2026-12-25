"""Pakai: jmk build --python fitur.jmk, lalu python3 pakai.py (butuh numpy dan scikit-learn)"""
import random, re, time
from collections import Counter
import numpy as np
from sklearn.linear_model import LogisticRegression
import fitur

good = "bagus suka enak cepat ramah puas mantap murah".split()
bad = "jelek lambat mahal rusak kecewa kotor buruk hilang".split()
other = [f"kata{i}" for i in range(80)]
r = random.Random(0)
labels = [r.randint(0, 1) for _ in range(50000)]
texts = [" ".join(r.choices(other, k=12) + r.choices(good if y else bad, k=2)).capitalize() + "!" for y in labels]

start = time.perf_counter()
words = fitur.vocabulary(texts, 5)
x = fitur.bag_of_words(texts, words)
jamak = time.perf_counter() - start

def tokenize(text):
    return re.findall(r"[a-z0-9\x80-\U0010ffff]+", text.lower())

start = time.perf_counter()
counts = Counter(w for t in texts for w in tokenize(t))
words2 = {w: i for i, w in enumerate(w for w, n in counts.items() if n >= 5)}
x2 = np.zeros((len(texts), len(words2)))
for i, t in enumerate(texts):
    for w in tokenize(t):
        j = words2.get(w)
        if j is not None:
            x2[i, j] += 1
python = time.perf_counter() - start

assert words == words2 and np.array_equal(x, x2)
print(f"fitur {x.shape}: Jamak {jamak:.3f}s, Python {python:.3f}s, {python / jamak:.1f}x lebih cepat")
model = LogisticRegression().fit(x[:40000], labels[:40000])
print("akurasi scikit-learn:", model.score(x[40000:], labels[40000:]))
