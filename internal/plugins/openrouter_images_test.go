package plugins

import (
	"os/exec"
	"testing"
)

// Exercise the bundled module directly, without a webview, provider login or
// outbound requests. The frontend suite also covers the plugin bridge.
func TestOpenRouterImageOptions(t *testing.T) {
	t.Parallel()
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("Node.js is needed for bundled provider tests")
	}
	cmd := exec.CommandContext(t.Context(), node, "--input-type=module", "-e", `
import assert from 'node:assert/strict'
import {readFileSync} from 'node:fs'
const source=readFileSync('bundled/openrouter/client.js')
const {createClient}=await import('data:text/javascript;base64,'+source.toString('base64'))
const gemini='google/gemini-3-pro-image-preview'
const model=id=>({id,architecture:{input_modalities:['image','text'],output_modalities:['image','text']}})
const url='data:image/png;base64,YQ=='
const payloads=[]
const client=createClient({
  storage:{get:async()=>({})},secrets:{get:async()=> 'fixture'},
  net:{request:async req=>{
    const images=req.url.includes('/images')
    if(req.url.endsWith('/models'))return {status:200,text:JSON.stringify({data:[model(images?'flux':gemini)]})}
    payloads.push(req.json)
    const reply=images?{data:[{b64_json:'YQ=='},{b64_json:'Yg=='}]}:
      {choices:[{message:{images:[{image_url:{url}}],content:'Notes'}},{message:{content:[{type:'image_url',image_url:{url}}]}}]}
    return {status:200,text:JSON.stringify(reply)}
  }},
})
const ctx={signal:new AbortController().signal}
const attachments=['Target layer','Layer mask','Artboard style reference'].map(name=>({name,kind:'image',mime:'image/png',data:'YQ=='}))
const imageOptions={aspectRatio:'4:5',imageSize:'4K',count:2,seed:7,background:'transparent',quality:'high',editMode:'edit'}
const run=model=>client.generateImage({model,prompt:'Edit',attachments,imageOptions},ctx)
const chat=await run(gemini)
assert.equal(chat.images.length,2)
assert.equal(chat.text,'Notes')
assert.equal(chat.data,chat.images[0].data)
assert.deepEqual(payloads[0].image_config,{aspect_ratio:'4:5',image_size:'4K'})
assert.equal(payloads[0].messages[0].content.filter(p=>p.type==='image_url').length,3)
assert.equal(payloads[0].seed,7)
const native=await run('flux')
assert.equal(native.images.length,2)
assert.equal(native.images[1].data,'Yg==')
const {n,input_references,quality,background,seed}=payloads[1]
assert.deepEqual([n,input_references.length,quality,background,seed],[2,3,'high','transparent',7])
const legacy=await client.generateImage({model:gemini,prompt:'Create',attachments:[]},ctx)
assert.deepEqual([legacy.mime,legacy.data],['image/png','YQ=='])
assert.equal(payloads[2].image_config,undefined)
`)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("image client: %v\n%s", err, out[max(0, len(out)-1200):])
	}
}
