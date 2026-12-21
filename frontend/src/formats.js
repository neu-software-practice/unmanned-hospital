export const splitList = (s) =>
  s
    .split(/[，,、\n]/)
    .map((t) => t.trim())
    .filter(Boolean)
export const formatDate = (t) => new Date(Number(t)).toLocaleString('zh-CN', { hour12: false })
export function money(n) {
  const v = BigInt(n ?? 0)
  const s = (v < 0 ? -v : v).toString().padStart(3, '0')
  return (v < 0 ? '−' : '') + '¥' + s.slice(0, -2) + '.' + s.slice(-2)
}
export function cents(str) {
  if (!/^\d+(\.\d{1,2})?$/.test(str)) throw Error('金额最多两位小数')
  const [units, fraction = ''] = str.split('.')
  const n = Number(units + fraction.padEnd(2, '0'))
  if (!Number.isSafeInteger(n) || !n) throw Error('请输入有效正金额')
  return n
}
