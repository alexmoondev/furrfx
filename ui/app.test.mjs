import test from "node:test"
import assert from "node:assert/strict"
import {readFile} from "node:fs/promises"
import {setTimeout as wait} from "node:timers/promises"
import {JSDOM} from "jsdom"

test("Волна от указателя и клавиатуры, смена раздела и уменьшение движения",async t=>{
  const dom=new JSDOM(await readFile("../dist/index.html","utf8"),{
    url:"http://127.0.0.1:8000/test/",runScripts:"outside-only",pretendToBeVisual:true
  })
  t.after(()=>dom.window.close())
  const {window:w}=dom
  const doc=w.document
  const motion={matches:false}
  w.matchMedia=()=>motion
  w.fetch=async()=>({ok:true,json:async()=>"RU"})
  w.eval(await readFile("../dist/app.js","utf8"))
  for(let i=0;i<80&&!doc.querySelector("main");i++)await wait(10)
  const button=doc.querySelectorAll(".nav-item")[1]
  button.getBoundingClientRect=()=>({left:10,top:15,width:100,height:40})
  for(const [key,value] of Object.entries({clientWidth:100,clientHeight:40,offsetWidth:100,offsetHeight:40})){
    Object.defineProperty(button,key,{value})
  }
  const press=(btn=0)=>button.querySelector("svg").dispatchEvent(new w.PointerEvent("pointerdown",
    {bubbles:true,isPrimary:true,clientX:30,clientY:25,button:btn}))
  const key=(key,repeat=false)=>button.dispatchEvent(new w.KeyboardEvent("keydown",{bubbles:true,key,repeat}))
  const wave=()=>button.querySelector(".press-wave")
  const center=()=>{
    const style=wave().style
    return [parseFloat(style.left)+parseFloat(style.width)/2,parseFloat(style.top)+parseFloat(style.height)/2]
  }
  press()
  assert.deepEqual(center(),[20,10])
  assert.equal(wave().getAttribute("aria-hidden"),"true")
  key("Enter")
  assert.deepEqual(center(),[50,20])
  assert.equal(button.querySelectorAll(".press-wave").length,1)
  wave().dispatchEvent(new w.Event("animationend"))
  key(" ")
  wave().dispatchEvent(new w.Event("animationcancel"))
  press(2)
  key("Enter",true)
  key("Tab")
  button.disabled=true
  press()
  button.disabled=false
  assert.equal(wave(),null)
  motion.matches=true
  press()
  key(" ")
  assert.equal(wave(),null)
  const original=doc.querySelector("main.page-enter")
  doc.querySelector(".preview button").click()
  await wait(10)
  assert.equal(doc.querySelector("main"),original)
  button.click()
  await wait(10)
  assert.notEqual(doc.querySelector("main.page-enter"),original)
  assert.ok(doc.querySelector(".preview .paused"))
})

test("Выбор файла, отмена, замена и переключение эффектов",async t=>{
  const dom=new JSDOM(await readFile("../dist/index.html","utf8"),{
    url:"http://127.0.0.1:8000/test/",runScripts:"outside-only",pretendToBeVisual:true
  })
  t.after(()=>dom.window.close())
  const {window:w}=dom
  const doc=w.document
  const calls=[]
  const commands=[]
  let trayAvailable=false
  w.matchMedia=()=>({matches:false})
  w.URL.createObjectURL=()=> "blob:local"
  w.URL.revokeObjectURL=()=>{}
  w.fetch=async (route,{body}={})=>{
    if(route==="window"){
      const command=JSON.parse(body)
      commands.push(command)
      return {ok:command!=="hide"||trayAvailable,text:async()=>"tray"}
    }
    if(route==="language" && !body)return {json:async()=>"RU"}
    if(route==="catalog")return {json:async()=>({ids:["wing","wing-grid"],dir:"/test/chibis"})}
    if(route==="chibi")return {ok:true,json:async()=>({name:"Нокс",author:"FurrFX Lab",preview:"",assets_type:JSON.parse(body)==="wing-grid"?"grid":"pictures"})}
    if(route==="export"){
      assert.equal(JSON.parse(body),"wing-grid")
      return {ok:true,json:async()=>({id:"wing-grid-pictures"})}
    }
    calls.push([route,route==="settings"?JSON.parse(body):body])
    return {ok:body.name!=="broken.gif", blob:async()=>new w.Blob(), text:async()=>"Некорректный файл"}
  }
  w.eval(await readFile("../dist/app.js","utf8"))
  const until=async fn=>{
    for(let i=0;i<80;i++){if(fn())return;await wait(10)}
    assert.fail(String(fn))
  }
  const button=text=>Array.from(doc.querySelectorAll("button")).find(el=>el.textContent===text)
  const pressed=text=>button(text)?.getAttribute("aria-pressed")==="true"
  await until(()=>pressed("Снежинки"))
  assert.equal(doc.querySelector('[aria-label="Синий"]').getAttribute("aria-pressed"),"true")
  const input=doc.querySelector('input[type="file"]')
  let opens=0
  input.click=()=>{opens++}
  const select=name=>{
    Object.defineProperty(input,"files",{value:name?[new w.File(["sample"],name)]:[],configurable:true})
    input.dispatchEvent(new w.Event("change",{bubbles:true}))
  }
  button("Картинки и GIF").click()
  assert.equal(opens,1)
  select(null)
  assert.ok(pressed("Снежинки"))
  button("Картинки и GIF").click()
  assert.equal(opens,2)
  select("кот.gif")
  await until(()=>pressed("Картинки и GIF"))
  assert.equal(calls[0][0],"image")
  assert.equal(calls[0][1].name,"кот.gif")
  button("Включить").click()
  await until(()=>button("Остановить"))
  assert.equal(calls.at(-1)[1].mode,"image")
  for(const [label,dir] of [["Справа налево","right"],["Сверху вниз","down"],["Слева направо","left"]]){
    button(label).click()
    await until(()=>pressed(label)&&calls.at(-1)[1].direction===dir)
  }
  button("Дождь").click()
  await until(()=>pressed("Дождь"))
  assert.equal(calls.at(-1)[1].mode,"rain")
  doc.querySelector('[role="switch"]').click()
  await until(()=>calls.at(-1)[1].eco)
  button("Картинки и GIF").click()
  await until(()=>pressed("Картинки и GIF"))
  assert.equal(opens,2)
  button("Сменить файл").click()
  assert.equal(opens,3)
  select("broken.gif")
  await until(()=>doc.body.textContent.includes("Некорректный файл"))
  assert.ok(doc.body.textContent.includes("кот.gif"))
  select("новый.png")
  await until(()=>doc.body.textContent.includes("новый.png"))
  button("Остановить").click()
  await until(()=>button("Включить"))
  assert.equal(calls.at(-1)[1].active,false)
  button("Хвост курсора").click()
  await until(()=>pressed("Хвост курсора"))
  button("Включить").click()
  await until(()=>calls.at(-1)[1].trail)
  button("ЧибикиБета").click()
  await until(()=>doc.body.textContent.includes("Нокс"))
  assert.ok(!button("Сохранить кадры"))
  const packs=doc.querySelector("select")
  packs.value="wing-grid"
  packs.dispatchEvent(new w.Event("change",{bubbles:true}))
  await until(()=>button("Сохранить кадры"))
  button("Сохранить кадры").click()
  await until(()=>packs.querySelector('option[value="wing-grid-pictures"]'))
  assert.equal(packs.value,"wing-grid")
  packs.value="wing-grid-pictures"
  packs.dispatchEvent(new w.Event("change",{bubbles:true}))
  await until(()=>!button("Сохранить кадры"))
  button("Включить").click()
  await until(()=>calls.at(-1)[1].pet)
  assert.equal(calls.at(-1)[1].trail,true)
  button("Снежинки").click()
  await until(()=>pressed("Снежинки"))
  button("Включить").click()
  await until(()=>calls.at(-1)[1].active)
  assert.equal(calls.at(-1)[1].trail,true)
  assert.equal(calls.at(-1)[1].pet,true)
  for(const [id,title] of [["EU","Desktop effects"],["PL","Efekty pulpitu"],["ES","Efectos de escritorio"],["DE","Desktop-Effekte"],["RU","Эффекты рабочего стола"]]){
    doc.querySelector(".lang").click()
    await until(()=>doc.querySelector('[role="dialog"]'))
    Array.from(doc.querySelectorAll('[role="dialog"] button')).find(e=>e.textContent.startsWith(id)).click()
    await until(()=>doc.querySelector("h1").textContent===title&&!doc.querySelector('[role="dialog"]'))
    w.dispatchEvent(new w.Event("furrfx-close"))
    await until(()=>doc.querySelector('[role="alertdialog"]'))
    assert.ok(!doc.querySelector('[role="alertdialog"]').textContent.includes("undefined"))
    doc.dispatchEvent(new w.KeyboardEvent("keydown",{key:"Escape",bubbles:true}))
    await until(()=>!doc.querySelector('[role="alertdialog"]'))
  }
  assert.deepEqual(commands,["ready"])
  const applied=calls.length
  w.dispatchEvent(new w.Event("furrfx-close"))
  await until(()=>button("Скрыть в трей"))
  button("Скрыть в трей").click()
  await until(()=>doc.body.textContent.includes("Системный трей недоступен"))
  trayAvailable=true
  button("Скрыть в трей").click()
  await until(()=>!doc.querySelector('[role="alertdialog"]'))
  assert.equal(calls.length,applied)
  assert.ok(button("Остановить"))
  w.dispatchEvent(new w.Event("furrfx-close"))
  await until(()=>button("Закрыть программу"))
  button("Закрыть программу").click()
  await until(()=>!doc.querySelector('[role="alertdialog"]'))
  assert.deepEqual(commands,["ready","hide","hide","quit"])
})
