// Independent reference for the two-column, intercept-included model.
import { readFile, writeFile } from 'node:fs/promises'
import { WebR } from 'webr'

const { version } = JSON.parse(await readFile(new URL('../package.json', import.meta.resolve('webr')), 'utf8'))
if (version !== '0.6.1') throw new Error('Regenerate with webr@0.6.1')
const path = process.argv[2]
if (!path) throw new Error('Pass the fixture path as the only argument')
const webR = new WebR()
await webR.init()
try {
  const R = await webR.evalRString('as.character(getRversion())')
  if (R !== '4.6.0') throw new Error('R 4.6.0 required')
  const result = { R, webR: version, cases: [], tails: [] }
  const vector = xs => 'c(' + xs.map(x => x ?? 'NA_real_').join(',') + ')'
  const array = async expression => (await webR.evalR(expression)).toArray()
  const fit = async (name, x, y) => {
    const rows = await array(`{
      x <- ${vector(x)}
      y <- ${vector(y)}
      included <- complete.cases(x,y)
      m <- lm(y ~ x, na.action=na.omit)
      s <- summary(m)
      df <- df.residual(m)
      ci <- confint(m,level=.95)
      which(included)
    }`)
    const expected = {}
    for (const [index, term] of ['intercept','slope'].entries()) {
      const values = await array(`{
        a <- s$coefficients[${index+1},]
        c(a, log(2)+pt(-abs(a[3]),df,log.p=TRUE),ci[${index+1},])
      }`)
      for (const [i, suffix] of ['', 'SE', 'T', 'P', 'LogP', 'Lower95', 'Upper95'].entries()) expected[term+suffix] = values[i]
    }
    const summary = await array(`c(df,s$sigma,s$r.squared,s$adj.r.squared,s$fstatistic[1],pf(s$fstatistic[1],1,df,lower.tail=FALSE))`)
    for (const [i, key] of ['residualDF','residualSE','rSquared','adjustedRSquared','fStatistic','fP'].entries()) expected[key]=summary[i]
    const diagnostics = {}
    for (const [key,f] of Object.entries({fitted:'fitted',residual:'residuals',leverage:'hatvalues',standardized:'rstandard',cookDistance:'cooks.distance'})) {
      diagnostics[key]=await array(f+'(m)')
    }
    result.cases.push({ name, x, y, rows, expected, diagnostics })
  }
  await fit('missing and influential', [0,1,null,2,3,4,5,6,9], [3,2,8,4,4,5,null,9,26])
  await fit('negative slope and ties', [4,4,1,4,2,1,3,3,5], [9,6,17,10,14,15,12,13,3])
  await fit('one residual degree of freedom', [-2,0,5], [12,5,8])
  await fit('small residuals', [-4,-3,-2,-1,0,1,2,3,4], [-6.99,-5.04,-3,-1.02,1,3,4.98,7,9.03])
  // NIST StRD Norris, Ozone Monitor Calibration.
  // https://www.itl.nist.gov/div898/strd/lls/data/LINKS/DATA/Norris.dat
  await fit('NIST Norris',
    [.2,337.4,118.2,884.6,10.1,226.5,666.3,996.3,448.6,777,558.2,.4,.6,775.5,666.9,338,447.5,11.6,556,228.1,995.8,887.6,120.2,.3,.3,556.8,339.1,887.2,999,779,11.1,118.3,229.2,669.1,448.9,.5],
    [.1,338.8,118.1,888,9.2,228.1,668.5,998.5,449.1,778.9,559.2,.3,.1,778.1,668.8,339.3,448.9,10.8,557.7,228.3,998,888.8,119.6,.3,.6,557.6,339.3,888,998.5,778.9,10.2,117.6,228.9,668.4,449.2,.2])
  for (const [df,t] of [[1,0],[1,1e200],[2,10],[8,1e-9],[25,2.1],[2100,100],[49998,1.96],[49998,35]]) {
    const [p,logP,critical] = await array(`c(2*pt(-${t},${df}),log(2)+pt(-${t},${df},log.p=TRUE),qt(.975,${df}))`)
    result.tails.push({df,t,p,logP,critical})
  }
  await writeFile(path, JSON.stringify(result, null, 2) + '\n')
} finally {
  webR.close()
}
