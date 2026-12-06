export function safeJsonParse<T>(
  raw: string | null | undefined,
  fallback: T,
  onError?: (err: unknown) => void
): T {
  if (raw === null || raw === undefined || raw.trim() === '') {
    return fallback
  }

  try {
    return JSON.parse(raw) as T
  } catch (err) {
    onError?.(err)
    return fallback
  }
}

export function tryJsonParse<T = unknown>(
  raw: string | null | undefined
): { ok: true; value: T } | { ok: false; error: unknown } {
  if (raw === null || raw === undefined || raw.trim() === '') {
    return { ok: false, error: new SyntaxError('Empty JSON input') }
  }

  try {
    return { ok: true, value: JSON.parse(raw) as T }
  } catch (error) {
    return { ok: false, error }
  }
}
