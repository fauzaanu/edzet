function details(error: unknown) {
  if (!(error instanceof Error) || typeof error.cause !== 'object' || error.cause === null) return null
  return error.cause as { code?: string; message?: string }
}

export function errorCode(error: unknown) {
  return details(error)?.code
}

export function errorMessage(error: unknown) {
  return details(error)?.message ?? (error instanceof Error ? error.message : String(error))
}
