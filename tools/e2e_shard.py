#!/usr/bin/env python3
"""流す E2E を、同時に動かすクラスタの数に分けて、1つ分の正規表現を出す(CI の e2e ジョブ)。

なぜ: E2E はほとんどがクラスタの反応を待つ時間なので、クラスタを分けて同時に流すと、その分早く終わるため。
分け方: 一斉に走るテスト(Parallel)と、1つずつ走るテストを別々に、名前の順に配る。
テストを足しても表を直さなくてよく、似た名前の重いテスト(TestDowntime_ など)は別々のクラスタに散る。

使い方:
  tools/e2e_shard.py 正規表現 番号 数    番号は 1 から。例: tools/e2e_shard.py . 1 3
                                        テストが分ける数より少なくて、
                                        この番号の分が無ければ、何も出さない
"""
import os
import re
import sys

E2E_DIRECTORY = os.path.join(os.path.dirname(os.path.abspath(__file__)), "..", "e2e")
TEST_START = re.compile(r"^func (Test\w+)\(", re.M)


def find_tests(sources):
    """ソースから、テストの名前と、一斉に走るか(Parallel を呼ぶか)の対応を作る。"""
    found = {}
    for source in sources:
        starts = list(TEST_START.finditer(source))
        for index, start in enumerate(starts):
            end = starts[index + 1].start() if index + 1 < len(starts) else len(source)
            if start.group(1) != "TestMain":
                found[start.group(1)] = ".Parallel()" in source[start.start():end]
    return found


def shard(tests, pattern, number, total):
    """pattern に当てはまるテストのうち、number 番目(1 から)のクラスタで流すものを返す。"""
    if not 1 <= number <= total:
        raise ValueError(f"番号は 1 から {total} です: {number}")
    names = sorted(name for name in tests if re.search(pattern, name))
    if not names:
        # 空のまま進むと、どのクラスタでも何も流さずに「通った」ことになる
        raise ValueError(f"当てはまる E2E がありません: {pattern}")
    # 1つずつ走るものの後ろに、一斉に走るものを続けて配る(別々に 1 番から配ると、余りが 1 番に偏る)
    ordered = [name for name in names if not tests[name]] + [name for name in names if tests[name]]
    return ordered[number - 1::total]


def read_sources():
    """E2E のテストのファイルを全部読む。"""
    sources = []
    for name in sorted(os.listdir(E2E_DIRECTORY)):
        if name.endswith("_test.go"):
            with open(os.path.join(E2E_DIRECTORY, name), encoding="utf-8") as handle:
                sources.append(handle.read())
    return sources


def main(arguments):
    """引数に合う正規表現を出す。"""
    if len(arguments) != 3:
        print(__doc__, file=sys.stderr)
        return 2
    names = shard(find_tests(read_sources()), arguments[0], int(arguments[1]), int(arguments[2]))
    if names:
        print("^(" + "|".join(names) + ")$")
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
