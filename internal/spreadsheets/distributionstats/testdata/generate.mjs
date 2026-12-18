// Copy to a private npm workspace with webr@0.6.1 and ws@8.23.3.
import { WebR } from 'webr'
import { readFile } from 'node:fs/promises'

const { version } = JSON.parse(await readFile(new URL('../package.json', import.meta.resolve('webr')), 'utf8'))
if (version !== '0.6.1') throw Error('Expected WebR 0.6.1')
const engine = new WebR()
await engine.init()
try {
  const R = await engine.evalRString('as.character(getRversion())')
  if (R !== '4.6.0') throw Error('Expected R 4.6.0')
  const x = [4, 4, 0, 2, -9, 2, null, 7, 8, 120, -1, 9]
  const y = [3, 3, 9, 5, 3, 8, 7, null, 1, 2, 6, 4]
  const weights = [2, 3, 2, 4, 1, 3, 3, 2, 0, 1, null, 1]
  const vector = xs => 'c(' + xs.map(v => v ?? 'NA_real_').join(',') + ')'
  const array = async expr => (await engine.evalR(expr)).toArray()
  const cases = []
  for (const w of [null, weights]) {
    const rows = await array(`{
      x <- ${vector(x)}
      y <- ${vector(y)}
      w <- ${vector(w ?? x.map(() => 1))}
      i <- which(complete.cases(x,w) & w > 0)
      j <- which(complete.cases(x,y,w) & w > 0)
      z <- rep(x[i],w[i])
      a <- rep(x[j],w[j])
      b <- rep(y[j],w[j])
      i
    }`)
    const paired = await array('j')
    const summary = await array(`{
      q <- quantile(z,c(.25,.5,.75),type=7)
      d <- 1.5 * IQR(z,type=7)
      c(length(z),sum(z),mean(z),min(z),max(z),var(z),mean((z-mean(z))^2),
        q,IQR(z,type=7),mad(z,constant=1.4826),range(z[z>=q[1]-d & z<=q[3]+d]),
        quantile(z,c(0,.17,.89,1),type=7))
    }`)
    const pair = await array(`c(length(a),cov(a,b),mean((a-mean(a))*(b-mean(b))),
      cor(a,b),cor(a,b,method="spearman"),cor(a,b,method="kendall"))`)
    cases.push({ weights: w, rows, paired, summary, pair })
  }
  console.log(JSON.stringify({ R, webR: version, x, y, cases }, null, 2))
} finally {
  await engine.close()
}
