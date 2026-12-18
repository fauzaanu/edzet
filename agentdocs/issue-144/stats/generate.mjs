// Run in an isolated npm directory with webr@0.6.1, as described in README.md.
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
  const result = { R, webR: version, summaries: [], pairs: [] }
  const vector = xs => 'c(' + xs.map(x => x ?? 'NA_real_').join(',') + ')'
  const array = async expression => (await webR.evalR(expression)).toArray()
  const summary = async (name, x, p, weights) => {
    const w = weights ?? x.map(() => 1)
    const rows = await array(`{
      x <- ${vector(x)}
      w <- ${vector(w)}
      complete <- complete.cases(x,w)
      included <- complete & w > 0
      z <- rep(x[included], w[included])
      which(included)
    }`)
    const names = ['count', 'missing', ...(weights ? ['frequency', 'zeroWeight'] : []),
      'sum', 'mean', 'min', 'max', 'varianceSample', 'variancePopulation', 'median', 'mad', 'iqr', 'percentile']
    const estimates = await array(`c(sum(included), sum(!complete),
      ${weights ? 'length(z), sum(complete & w == 0),' : ''}
      if (length(z)) c(sum(z),mean(z),min(z),max(z),var(z),mean((z-mean(z))^2),
        median(z),mad(z,constant=1.4826),IQR(z,type=7),quantile(z,${p},type=7,names=FALSE))
      else rep(NA_real_,10))`)
    result.summaries.push({name,x,p,weights,rows,expected:Object.fromEntries(names.map((n,i) => [n,estimates[i]]))})
  }
  const pair = async (name, x, y) => {
    const rows = await array(`{
      x <- ${vector(x)}
      y <- ${vector(y)}
      included <- complete.cases(x,y)
      a <- x[included]
      b <- y[included]
      which(included)
    }`)
    const [covariance,pearson,spearman,kendall] = await array(`if (length(a)<2) rep(NA_real_,4) else suppressWarnings(c(cov(a,b), cor(a,b), cor(a,b,method="spearman"), cor(a,b,method="kendall")))`)
    result.pairs.push({name,x,y,rows,expected:{covariance,pearson,spearman,kendall}})
  }
  await summary('signed ties and missing', [0,-3,8,null,2,0,15,2], .13)
  await summary('frequency weights', [2,-4,1,null,30,7,12], .83, [3,1,2,4,0,2,null])
  await summary('constant', [2,2,2,2], .8)
  await summary('singleton', [null,12], 1)
  await summary('all missing', [null,null], .5)
  await summary('replicated singleton', [3,7], .4, [0,4])
  await summary('NIST NumAcc1', [10000001,10000003,10000002], .5)
  await pair('independent ties', [1,2,2,5,8,null,7,1,2,2], [3,6,6,2,2,1,null,7,4,2])
  await pair('inverse', [1,2,3,4], [4,3,2,1])
  await pair('constant margin', [5,5,5], [2,3,7])
  await pair('insufficient', [1,2,null], [null,3,2])
  await pair('near collinear', [1,2,3,4,5,6,7], [2,4,6.00001,8,9.99999,12,14])
  await pair('large offset', [1e12-2,1e12-1,1e12,1e12+1,1e12+2], [7,1,2,9,6])
  await writeFile(path, JSON.stringify(result, null, 2) + '\n')
} finally {
  webR.close()
}
