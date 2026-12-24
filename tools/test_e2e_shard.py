"""e2e_shard.py のテスト。分けたことで、流し忘れるテストが出ないことを、特に確かめる。"""
import re
import unittest

import affected
import e2e_shard

TOTAL = 3


class ShardTest(unittest.TestCase):
    def setUp(self):
        self.tests = e2e_shard.find_tests(e2e_shard.read_sources())

    def test_合わせると全部で重なりが無い(self):
        for pattern in [".", affected.e2e(["runner/src/volume/model/volume.go"], lambda path: "")]:
            wanted = sorted(name for name in self.tests if re.search(pattern, name))
            split = [name for number in range(1, TOTAL + 1) for name in e2e_shard.shard(self.tests, pattern, number, TOTAL)]
            self.assertTrue(wanted)
            self.assertEqual(sorted(split), wanted, pattern)

    def test_1つずつ走るものも偏らない(self):
        serial = [sum(not self.tests[name] for name in e2e_shard.shard(self.tests, ".", number, TOTAL)) for number in range(1, TOTAL + 1)]
        self.assertLessEqual(max(serial) - min(serial), 1)

    def test_Parallelを呼ぶかを見分ける(self):
        source = "func TestMain(main *testing.M) {}\nfunc TestA_One(test *testing.T) {\n\ttest.Parallel()\n}\nfunc TestB_Two(test *testing.T) {}\n"
        self.assertEqual(e2e_shard.find_tests([source]), {"TestA_One": True, "TestB_Two": False})

    def test_テストが足りなければ空(self):
        self.assertEqual(e2e_shard.shard({"TestA_One": False}, ".", 2, TOTAL), [])

    def test_番号の範囲の外は断る(self):
        with self.assertRaises(ValueError):
            e2e_shard.shard({"TestA_One": False}, ".", 4, TOTAL)

    def test_1件も当てはまらなければ断る(self):
        for tests, pattern in [({}, "."), (self.tests, "^TestNothing_")]:
            with self.assertRaises(ValueError):
                e2e_shard.shard(tests, pattern, 1, TOTAL)


if __name__ == "__main__":
    unittest.main()
