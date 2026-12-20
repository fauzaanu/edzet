// Mirror ValidateCustomLibrarySpec for immediate feedback. The Go service
// revalidates the exact reviewed string before starting either installer.
export function validateCustomLibrarySpec(runtimeID: string, raw: string) {
  const spec = raw.replace(/^ +| +$/g, '')
  if (runtimeID === 'python') {
    const start = spec.search(/[=!<>~]/)
    const name = start < 0 ? spec : spec.slice(0, start)
    const clauses = start < 0 ? [] : spec.slice(start).split(',')
    if (spec.length > 128 || spec.includes('..') ||
      !/^[A-Za-z0-9]([A-Za-z0-9._-]{0,62}[A-Za-z0-9])?$/.test(name) ||
      !clauses.every(clause => /^(==|!=|>=|<=|>|<|~=)[A-Za-z0-9.*+-]+$/.test(clause))) {
      return { error: 'Enter one PyPI package name, optionally with a version such as requests==2.32.3.' }
    }
  } else if (runtimeID === 'r') {
    if (!/^[A-Za-z][A-Za-z0-9.]{1,63}$/.test(spec) || spec.endsWith('.')) {
      return { error: 'Enter one CRAN package name, such as ggplot2 or data.table.' }
    }
  } else {
    return { error: 'The built-in Go sandbox does not accept external libraries.' }
  }
  return { spec }
}
