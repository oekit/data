package cached_test

import (
	"github.com/oekit/data/cached"
	"github.com/oekit/redisx"
)

// redisx.BloomFilter 必须天然满足 cached.BloomChecker（WithBloomFilter 的
// README 装配声明）。此前 Add 签名是单 error，redisx.BloomFilter 返回
// (bool, error) 反而不满足接口——README 主路径编译不过，消费方被迫自写
// 适配层。本钉子保证两侧签名再漂移时 CI 当场红，而不是用户编译时才发现。
var _ cached.BloomChecker = (*redisx.BloomFilter)(nil)
