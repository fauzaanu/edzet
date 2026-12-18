// Run with webr@0.6.1 and ws installed in a temporary directory.
// node --input-type=module < generate.mjs > reference.json
import { WebR } from 'webr'
import { readFileSync } from 'node:fs'
const webR = new WebR()
await webR.init()
try {
  await webR.evalRVoid(readFileSync('reference.R','utf8'))
  const out = {}
  for (const name of ['linear','binary','counts','long']) {
    out[name] = await (await webR.evalR('reference('+name+')')).toArray()
  }
  out.longData = await (await webR.evalR('as.numeric(as.matrix(longley))')).toArray()
  console.log(JSON.stringify(out,null,2))
} finally {
  webR.close()
}
