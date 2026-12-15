package common

// MaxWalletAmountMicros caps a single credit, adjustment or allowance at
// 1,000,000 CNY. Alert thresholds use the same bound.
const MaxWalletAmountMicros int64 = 1_000_000_000_000
