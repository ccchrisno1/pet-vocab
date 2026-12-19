//go:build dev

package logging

// defaultLevel 在 dev 构建（wails dev）中默认 debug。
// 注意：wails dev 会通过环境变量 loglevel 传入级别（默认 Info），
// 因此实际运行时该变量通常优先于这里的默认值。
const defaultLevel = Debug
