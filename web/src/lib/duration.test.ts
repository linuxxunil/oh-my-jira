import { expect, test } from 'vitest'
import { formatDuration, parseDuration } from './duration'

test('Jira 時間格式', () => {
  expect(parseDuration('1w 2d 3h 4m')).toBe(144000 + 57600 + 10800 + 240)
  expect(parseDuration('1.5h')).toBe(5400)
  expect(parseDuration('abc')).toBeNull()
  expect(parseDuration('')).toBeNull()
  expect(formatDuration(5400)).toBe('1h 30m')
  expect(formatDuration(0)).toBe('0m')
})
