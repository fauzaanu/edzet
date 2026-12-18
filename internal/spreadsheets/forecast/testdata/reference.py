"""Independent high precision reference for conditional ARIMA(1,1,1).
Solve both normal equations by Newton iteration with numerical derivatives.
Run with Python 3.15 decimal. No Go or third-party dependencies.
"""
from decimal import Decimal as D, getcontext
getcontext().prec = 60
x = [2, 5, 1, 7, 4, 8, 3, 9, 7, 8, 8, 5, 6, 3, 4, 2, 1, 5, 7, 11]
z = [D(b-a) for a,b in zip(x,x[1:])]
def objective(p,q):
    e = s = D(0)
    for a,b in zip(z,z[1:]):
        e = b-p*a-q*e
        s += e*e
    return s,e
def f(p,q):
    return objective(p,q)[0]
h = D('1e-12')
p,q = min(((D(i)/10,D(j)/10) for i in range(-9,10) for j in range(-9,10)), key=lambda r:f(*r))
for _ in range(10):
    a = (f(p+h,q)-f(p-h,q))/(2*h)
    b = (f(p,q+h)-f(p,q-h))/(2*h)
    u = (f(p+h,q)-2*f(p,q)+f(p-h,q))/h**2
    v = (f(p,q+h)-2*f(p,q)+f(p,q-h))/h**2
    w = (f(p+h,q+h)-f(p+h,q-h)-f(p-h,q+h)+f(p-h,q-h))/(4*h*h)
    p,q = p-(a*v-b*w)/(u*v-w*w), q-(b*u-a*w)/(u*v-w*w)
s,e = objective(p,q)
print(p,q,s,e)
print(x[-1]+p*z[-1]+q*e)
