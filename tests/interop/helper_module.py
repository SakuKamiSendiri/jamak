class Counter:
    def __init__(self, start=0, *, step=1):
        self.value, self.step = start, step
    def add(self, n=1):
        self.value += n * self.step
        return self
    def __call__(self, x):
        return x * 2

def fail(kind):
    raise {"value": ValueError, "key": KeyError}[kind]("bad " + kind)

def pairs():
    return [("a", 1), ("b", 2)]

def show(text):
    print("python:", text)

def each(f, items):
    return [f(x) for x in items]

def safe(f, x):
    try:
        return f(x)
    except Exception as e:
        return f"{type(e).__name__}: {e}"

def twice(f):
    return lambda x: f(f(x))

class Show:
    def __getitem__(self, key):
        return repr(key)
    def __setitem__(self, key, value):
        self.last = (key, value)

class Noisy:
    def __init__(self, f): self.f = f
    def __del__(self): self.f(1)

def call(f, text):
    return f(text) + " " + f(text, times=5) + " " + f(text, "?")

saved = []
def keep(f):
    saved.append(f)
    return f

def kept():
    return [f(1) for f in saved[:3]]
