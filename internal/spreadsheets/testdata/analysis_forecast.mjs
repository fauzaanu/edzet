// Cross-check expanding-window forecasts with independent base R calculations.
import { readFile, writeFile } from 'node:fs/promises'
import { WebR } from 'webr'

const { version } = JSON.parse(await readFile(new URL('../package.json', import.meta.resolve('webr')), 'utf8'))
if (version !== '0.6.1') throw new Error('Use webr@0.6.1')
const r = new WebR()
await r.init()
try {
  const R = await r.evalRString('as.character(getRversion())')
  if (R !== '4.6.0') throw new Error('Use R 4.6.0')
  const array = async expression => (await r.evalR(expression)).toArray()
  const values = await array(`{
    y <- c(12,16,15,18,12,14,16,20,11,17,15,22,13,15,17,24,14,16,21,17,12,19,16,25)
    h <- 1:3
    predict.series <- function(x, model) {
      n <- length(x)
      if (model == "arima") {
        z <- x - mean(x)
        fit <- lm(z[-1] ~ 0 + z[-n])
        phi <- unname(coef(fit))
        e <- residuals(fit)
        sd <- sqrt(sum(e^2)/(length(e)-2)) * sqrt(cumsum(phi^(2*(h-1))))
        point <- mean(x) + phi^h * z[n]
      } else if (model == "smoothing") {
        level <- as.numeric(filter(.4*x[-1], .6, method="recursive", init=x[1]))
        e <- x[-1] - c(x[1], head(level,-1))
        sd <- sqrt(mean(e^2) * (1 + (h-1)*.4^2))
        point <- rep(tail(level,1),length(h))
      } else {
        period <- if (model == "seasonalNaive") 4 else 1
        e <- diff(x,lag=period)
        sd <- sqrt(mean(e^2) * ceiling(h/period))
        point <- rep(tail(x,period),length.out=length(h))
      }
      list(point=point, sd=sd, e=e)
    }
    score <- function(model) {
      folds <- lapply(seq(length(y)-max(h)-10,length(y)-max(h),by=2),function(i) {
        f <- predict.series(y[1:i],model)
        a <- abs(y[i+h]-f$point)
        cbind(a,a^2,a<=qnorm(.9)*f$sd,a<=qnorm(.975)*f$sd)
      })
      result <- Reduce("+",folds)/length(folds)
      result[,2] <- sqrt(result[,2])
      result
    }
    y
  }`)
  const cases = []
  for (const model of ['naive', 'seasonalNaive', 'smoothing', 'arima']) {
    await r.evalRVoid(`{
      f <- predict.series(y,"${model}")
      predictions <- cbind(f$point, predict.series(y,"naive")$point,
        outer(f$sd,qnorm(c(.1,.9,.025,.975)))+f$point,
        score("${model}"),score("naive"))
    }`)
    const rows = []
    for (let i=1; i<=3; i++) rows.push(await array(`as.numeric(predictions[${i},])`))
    const acf = await array('as.numeric(acf(f$e,lag.max=3,plot=FALSE)$acf)')
    const pacf = await array('c(1,as.numeric(pacf(f$e,lag.max=3,plot=FALSE)$acf))')
    cases.push({ model, rows, acf, pacf })
  }
  await writeFile(process.argv[2], JSON.stringify({ R, webR:version, values, cases }, null, 2)+'\n')
} finally {
  r.close()
}
