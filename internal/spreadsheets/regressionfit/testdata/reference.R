stopifnot(as.character(getRversion()) == "4.6.0")
x <- c(-4,-3,-2,-1,0,1,2,3,4,5,6,7)
g <- factor(rep(c("A","B"),6), levels=c("B","A"))
z <- c(1,4,0,2,5,3,6,1,3,2,0,4)
linear <- lm(c(1,5,2,4,4,6,3,7,8,9,8,12) ~ x*g)
binary <- glm(c(0,1,0,0,1,1,0,1,0,1,1,0) ~ x+z, family=binomial(),
              control=glm.control(epsilon=1e-14))
counts <- glm(c(0,1,2,1,5,2,3,1,6,7,4,3) ~ x+z+offset(log(z+1)),
              family=poisson(),control=glm.control(epsilon=1e-14))
# Refresh the final working weights at the converged coefficients.
binary <- update(binary, start=coef(binary))
counts <- update(counts, start=coef(counts))
long <- lm(Employed ~ ., data=longley)
reference <- function(model) {
  gaussian <- !inherits(model, "glm")
  crit <- if (gaussian) qt(.975,df.residual(model)) else qnorm(.975)
  co <- coef(model)
  se <- sqrt(diag(vcov(model)))
  pr <- predict(model,se.fit=TRUE)
  inv <- if (gaussian) identity else family(model)$linkinv
  out <- c(co,se,co-crit*se,co+crit*se,fitted(model),
           residuals(model,type="response"),hatvalues(model),
           if (gaussian) rstandard(model) else rstandard(model,type="pearson"),cooks.distance(model),
           inv(pr$fit-crit*pr$se.fit),inv(pr$fit+crit*pr$se.fit))
  if (gaussian) {
    pi <- predict(model,interval="prediction")
    out <- c(out, pi[,"lwr"],pi[,"upr"])
  }
  unname(c(out,deviance(model)))
}
