"""把 synth.js 錄成 WAV。需要 playwright 與 numpy。用法: python3 render.py"""
import pathlib, wave
import numpy as np
from playwright.sync_api import sync_playwright

here = pathlib.Path(__file__).parent
dst = here.parent.parent / "assets" / "sounds"
RATE = 32000
with sync_playwright() as p:
    b = p.chromium.launch()
    pg = b.new_page()
    pg.goto("about:blank")
    pg.add_script_tag(content=(here / "synth.js").read_text(encoding="utf-8") + "\nwindow.PACKS=PACKS;window.render=render;")
    for name in pg.evaluate("Object.keys(PACKS)"):
        for i, cue in enumerate(["wait", "done", "all"]):
            x = np.array(pg.evaluate("([n,i])=>render(n,i)", [name, i]))
            loud = np.flatnonzero(np.abs(x) > np.abs(x).max() * .004)
            x = x[max(loud[0] - 32, 0): loud[-1] + 1]
            f = min(len(x), int(RATE * .05))
            x[-f:] *= np.linspace(1, 0, f)
            # 各曲風調成差不多大聲:以最響的 0.2 秒為準,再限制峰值
            w = int(RATE * .2)
            e = np.convolve(x ** 2, np.ones(w) / w)[: len(x)].max() ** .5
            x *= min(.20 / e, .89 / np.abs(x).max())
            with wave.open(str(dst / f"{name}-{cue}.wav"), "wb") as o:
                o.setnchannels(1); o.setsampwidth(2); o.setframerate(RATE)
                o.writeframes((x * 32767).astype("<i2").tobytes())
            print(f"{name}-{cue}: {len(x)/RATE:.2f}s peak {np.abs(x).max():.2f} rms200 {np.convolve(x**2,np.ones(w)/w).max()**.5:.2f}")
    b.close()
