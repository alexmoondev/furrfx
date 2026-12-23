import {useEffect, useRef, useState} from "react"
import {createRoot} from "react-dom/client"
import * as Dialog from "@radix-ui/react-dialog"
import * as AlertDialog from "@radix-ui/react-alert-dialog"
import {PanelBottomClose,Power} from "lucide-react"
import {languages,strings} from "./languages"
import * as Switch from "@radix-ui/react-switch"
import {Snowflake, CloudRain, Images, Pipette, Check, Play, Square, Pause,
  FolderOpen, Leaf, Gauge, Layers, Palette, Monitor, Languages, MousePointer2, Cat, RotateCw, X, ArrowRight, ArrowLeft, ArrowDown, Download} from "lucide-react"
import {clsx} from "clsx"
import {twMerge} from "tailwind-merge"

const cn = (...args) => twMerge(clsx(args))
const modes = [
  ["snow",Snowflake],
  ["rain",CloudRain],
  ["image",Images]
]
const colors = [
  ["#58a6ff","blue"],["#fffafa","white"],["#7ff0f0","cyan"],
  ["#78e6a0","green"],["#ffbe5a","gold"],["#ff8cbe","pink"],["#bd9cff","lilac"]
]
const initial = {mode:"snow", color:colors[0][0], speed:100, density:50, active:false, eco:false, direction:"left", lang:"RU", trail:false, trailColor:"#58a6ff", trailLength:20, pet:false}
async function post(route,body) {
  const response = await fetch(route,{method:"POST",body})
  if (!response.ok) throw Error((await response.text()).trim())
  return response
}

// One capture handler covers nested icons and both Radix portals. CSS owns
// the animation, so pressing a button doesn't re-render the preview.
const reduceMotion=window.matchMedia("(prefers-reduced-motion: reduce)")
function ripple(event){
  if(reduceMotion.matches||event.repeat)return
  const pointer=event.type==="pointerdown"
  if(pointer ? event.button!==0||!event.isPrimary : event.key!=="Enter"&&event.key!==" ")return
  const button=event.target.closest("button,.custom")
  if(!button||button.matches(":disabled,[aria-disabled=true]"))return

  const rect=button.getBoundingClientRect()
  if(!rect.width||!rect.height)return
  // Convert the visual bounds back to local coordinates for scaled swatches.
  const width=button.clientWidth, height=button.clientHeight
  const x=pointer?(event.clientX-rect.left)*button.offsetWidth/rect.width-button.clientLeft:width/2
  const y=pointer?(event.clientY-rect.top)*button.offsetHeight/rect.height-button.clientTop:height/2
  const radius=Math.hypot(Math.max(x,width-x),Math.max(y,height-y))
  const wave=document.createElement("span")
  wave.className="press-wave"
  wave.setAttribute("aria-hidden","true")
  Object.assign(wave.style,{left:x-radius+"px",top:y-radius+"px",width:2*radius+"px",height:2*radius+"px"})
  const remove=()=>wave.remove()
  wave.addEventListener("animationend",remove,{once:true})
  wave.addEventListener("animationcancel",remove,{once:true})
  button.querySelector(":scope > .press-wave")?.remove()
  button.append(wave)
}

// Keep the preview stable as the user adjusts speed and density.
const random = n => (Math.sin(n*12.9898)*43758.5453) % 1 + 1
const unit = n => random(n)%1
function Preview({config, file, page, t, pet, paused, setPaused}) {
  const {density, speed, eco, direction} = config
  const mode=page
  const active=page==="pet"||page==="trail"?config[page]:config.active
  const color=page==="trail"?config.trailColor:config.color
  const [hidden,setHidden] = useState(document.hidden)
  useEffect(()=>{
    const update = () => setHidden(document.hidden)
    document.addEventListener("visibilitychange",update)
    return ()=>document.removeEventListener("visibilitychange",update)
  },[])
  const picture = mode==="image"
  const rain = mode==="rain"
  const total = picture ? Math.ceil(density/10) : Math.round(density*(rain?1.9:1.15))
  const count = Math.ceil(total/(eco?2:1))
  const stopped = paused||hidden||active
  return <section aria-label={t.preview} className="preview relative isolate overflow-hidden">
    <div className={cn("absolute inset-0",stopped&&"paused")} aria-hidden style={{color}}>
      {mode==="pet" ? pet && <img className="pet-preview" alt="" src={pet.src}/> :
        mode==="trail" ? <div className="trail-preview">
          {Array.from({length:Math.ceil(config.trailLength/(eco?2:1))},(_,i)=>
            <span key={i} style={{opacity:1-i/config.trailLength, transform:"translate("+(-i*7)+"px,"+(12*Math.sin(i/5))+"px) scale("+(1-i/config.trailLength)+")"}}/>)}
          <MousePointer2 fill="currentColor" className="absolute -top-4 -left-2 text-cream" size={30}/>
        </div> : !active && !hidden && Array.from({length:count},(_,i)=>{
        const duration = (picture ? 7 : rain ? 0.82 : 5.6)*(1+unit(i+98)*.7)*100/speed
        const size = picture?54:rain?13+unit(i+4)*11:5+unit(i+7)*14
        return <span key={mode+direction+i} className={cn("particle",mode,picture&&direction==="right"&&"reverse",picture&&direction==="down"&&"drop")} style={{
          left:picture?(direction==="down"?unit(i+63)*90+"%":0):unit(i+63)*108+"%",top:picture?(direction==="down"?0:(8+unit(i+13)*67)+"%"):-26,
          animationDuration:duration+"s",animationDelay:-duration*unit(i+41)+"s",
          opacity:picture?1:.52+unit(i+34)*.48, height:size,width:rain?2:size
        }}>
          {picture ? <img className="size-full object-contain" src={paused ? file.still : file.url} alt=""/> :
            !rain && size>10 && <Snowflake size={size} strokeWidth={2.2}/>}
        </span>
      })}
    </div>
    <div className="absolute left-4 top-4 flex items-center gap-2 rounded-xl bg-ink/80 px-3 py-2 text-sm font-extrabold">
      {active?<><Monitor size={16} className="text-primary"/>{t.running}</>:<>
        {mode!=="pet"&&mode!=="trail"&&<button aria-label={paused?t.paused:t.pause}
          onClick={()=>setPaused(!paused)} className="text-primary p-1 -m-1">
          {paused?<Play size={15} fill="currentColor"/>:<Pause size={15} fill="currentColor"/>}
        </button>}{t.preview}</>}
    </div>
  </section>
}

function Range({icon:Icon,label,value,min,max,display,onChange}) {
  return <label className="block min-w-0">
    <span className="flex items-center gap-2 font-extrabold">
      <Icon aria-hidden size={19} className="text-dim"/>{label}
      <output className="ml-auto tabular-nums text-primary text-sm">{display}</output>
    </span>
    <span className="relative mt-2 flex h-6 items-center">
      <span className="block h-2 w-full overflow-hidden rounded-full bg-surface2">
        <span className="block h-full bg-primary rounded-full" style={{width:((value-min)/(max-min)*100)+"%"}}/>
      </span>
      <input type="range" min={min} max={max} value={value} aria-label={label}
        aria-valuetext={display} onChange={e=>onChange(Number(e.target.value))}/>
    </span>
  </label>
}

function ColorPicker({value, choose,t}) {
  const custom = !colors.some(([c])=>c===value)
  return <div className="flex flex-wrap gap-3 items-center">
    <span className="flex items-center gap-2 mr-auto font-extrabold"><Palette size={19} className="text-dim"/>{t.color}</span>
    <div className="flex flex-wrap items-center gap-3" role="group" aria-label={t.color}>
      {colors.map(([color,name])=><button key={color} title={t[name]} aria-label={t[name]}
        aria-pressed={value===color} onClick={()=>choose(color)}
        className={cn("swatch",value===color&&"picked")} style={{backgroundColor:color}}>
        {value===color&&<Check size={17} strokeWidth={3} className="text-ink"/>}
      </button>)}
      <label className={cn("custom relative flex items-center gap-2 rounded-xl px-3 py-2 bg-surface2 text-sm font-extrabold",custom&&"picked")}>
        <Pipette size={17} style={{color:custom?value:undefined}}/>{t.own}
        <input type="color" aria-label={t.own} className="absolute inset-0 size-full cursor-pointer opacity-0"
          value={value} onChange={e=>choose(e.target.value)}/>
      </label>
    </div>
  </div>
}


function Language({lang,t,choose}){
  return <Dialog.Root>
    <Dialog.Trigger className="lang flex items-center gap-3 px-4 py-3 bg-surface rounded-xl font-extrabold">
      <Languages size={21}/>{t.language}<span className="ml-auto text-primary">{lang}</span>
    </Dialog.Trigger>
    <Dialog.Portal>
      <Dialog.Overlay className="dialog-shade fixed inset-0 z-10 bg-black/70"/>
      <Dialog.Content className="language-dialog panel fixed z-20" aria-describedby={undefined}>
        <div className="mb-4 flex items-center justify-between gap-4">
          <Dialog.Title className="text-xl font-black text-balance">{t.chooseLang}</Dialog.Title>
          <Dialog.Close aria-label={t.close} className="rounded-lg p-2 hover:bg-surface2"><X size={20}/></Dialog.Close>
        </div>
        {Object.entries(languages).map(([id,name])=>
          <Dialog.Close key={id} onClick={()=>choose(id)} aria-pressed={lang===id}
            className={cn("flex w-full p-3 items-center gap-4 rounded-xl font-extrabold hover:bg-surface2",lang===id&&"bg-maroon")}>
            <span className="text-primary w-6">{id}</span>{name}{lang===id&&<Check size={18} className="ml-auto"/>}
          </Dialog.Close>)}
      </Dialog.Content>
    </Dialog.Portal>
  </Dialog.Root>
}

function ExitDialog({t}){
  const [open,setOpen]=useState(false)
  const [busy,setBusy]=useState(false)
  const [error,setError]=useState("")
  useEffect(()=>{
    const show=()=>{setError("");setOpen(true)}
    window.addEventListener("furrfx-close",show)
    post("window",JSON.stringify("ready")).catch(()=>{})
    return ()=>window.removeEventListener("furrfx-close",show)
  },[])
  async function send(command){
    if(busy)return
    setBusy(true)
    setError("")
    try{
      await post("window",JSON.stringify(command))
      setOpen(false)
    }catch(e){
      setError(e.message==="tray"?"noTray":"windowError")
    }finally{setBusy(false)}
  }
  return <AlertDialog.Root open={open} onOpenChange={value=>{if(!busy)setOpen(value)}}>
    <AlertDialog.Portal>
      <AlertDialog.Overlay className="dialog-shade fixed inset-0 z-30 bg-black/70"/>
      <AlertDialog.Content className="language-dialog panel fixed z-40">
        <div className="flex items-center justify-between gap-3">
          <AlertDialog.Title className="text-xl font-black text-balance">{t.exitTitle}</AlertDialog.Title>
          <AlertDialog.Cancel aria-label={t.cancel} disabled={busy} className="rounded-lg p-2 hover:bg-surface2"><X size={20}/></AlertDialog.Cancel>
        </div>
        <AlertDialog.Description className="mt-2 text-pretty text-dim font-semibold">{t.exitHint}</AlertDialog.Description>
        {error&&<p role="alert" className="mt-3 text-pretty text-sm text-accent font-bold">{t[error]}</p>}
        <div className="mt-5 grid gap-3">
          <button className="action justify-center bg-primary" disabled={busy} onClick={()=>send("hide")}>
            <PanelBottomClose size={20}/>{t.hideTray}
          </button>
          <button className="flex items-center justify-center gap-2 rounded-xl py-3 font-extrabold text-accent hover:bg-surface2"
            disabled={busy} onClick={()=>send("quit")}><Power size={19}/>{t.quitApp}</button>
        </div>
      </AlertDialog.Content>
    </AlertDialog.Portal>
  </AlertDialog.Root>
}

function App(){
  const [config,setConfig]=useState(initial)
  const [page,setPage]=useState("snow")
  const [paused,setPaused]=useState(()=>reduceMotion.matches)
  const [error,setError]=useState("")
  const [file,setFile]=useState(null)
  const [loading,setLoading]=useState(false)
  const [catalog,setCatalog]=useState({ids:[],dir:""})
  const [pet,setPet]=useState(null)
  const [exporting,setExporting]=useState(false)
  const [saved,setSaved]=useState("")
  const input=useRef(null)
  const latest=useRef(initial)
  const sending=useRef(false)
  const lastApplied=useRef(initial)
  const {active,lang,eco,speed,density,direction,color,trailColor,trailLength}=config
  const t=strings(lang)
  const extra=page==="trail"||page==="pet"
  const flag=extra?page:"active"
  const enabled=config[flag]
  useEffect(()=>{
    let mounted=true
    fetch("language").then(r=>r.json()).then(code=>{
      if(mounted && languages[code]){
        latest.current={...latest.current,lang:code}
        setConfig(latest.current)
      }
    }).catch(()=>{})
    return ()=>{mounted=false}
  },[])
  useEffect(()=>{document.documentElement.lang=lang==="EU"?"en":lang.toLowerCase()},[lang])

  async function change(patch){
    const previous=latest.current
    const next={...previous,...patch}
    setConfig(next)
    latest.current=next
    setError("")
    if(sending.current)return
    if(!next.active&&!next.trail&&!next.pet&&!previous.active&&!previous.trail&&!previous.pet)return
    sending.current=true
    try{
      let sent
      do{
        sent=latest.current
        await post("settings",JSON.stringify(sent))
        lastApplied.current=sent
      }while(sent!==latest.current)
    }catch(e){
      const old=lastApplied.current
      latest.current={...latest.current,active:old.active,trail:old.trail,pet:old.pet}
      setConfig(latest.current)
      setError(e.message.includes("композитинг")?t.compositor:lang==="RU"?e.message:t.failed)
    }finally{sending.current=false}
  }
  async function chooseLang(code){
    change({lang:code})
    try{await post("language",JSON.stringify(code))}
    catch{setError(strings(code).save)}
  }
  async function loadPet(id,refresh=false){
    setSaved("")
    setLoading(true);setError("")
    try{
      if(refresh){
        const list=await (await fetch("catalog")).json()
        setCatalog(list)
        if(!list.ids.includes(id))id=list.ids[0]
      }
      const data=await (await post("chibi",JSON.stringify(id))).json()
      setPet({...data,id,src:"data:image/png;base64,"+data.preview})
      if(latest.current.pet)change({})
    }catch(e){setError(t.badPack+" · "+e.message)}
    finally{setLoading(false)}
  }
  async function exportFrames(){
    setExporting(true);setError("");setSaved("")
    try{
      const {id}=await (await post("export",JSON.stringify(pet.id))).json()
      setCatalog(old=>({...old,ids:[...old.ids,id]}))
      setSaved(id)
    }catch(e){setError(t.exportFailed+" · "+e.message)}
    finally{setExporting(false)}
  }
  function navigate(id){
    if(id==="image"&&!file){input.current.click();return}
    setPage(id);setError("")
    if(id==="pet"){if(!pet)loadPet("wing",true)}
    else if(id!=="trail")change({mode:id})
  }
  async function upload(e){
    const selected=e.target.files[0]
    if(!selected)return
    e.target.value=""
    if(selected.size>12*1024*1024){setError(t.large);return}
    setLoading(true)
    try{
      const response=await post("image",selected)
      const still=URL.createObjectURL(await response.blob())
      if(file){URL.revokeObjectURL(file.url);URL.revokeObjectURL(file.still)}
      setFile({url:URL.createObjectURL(selected),still,name:selected.name})
      setPage("image")
      change({mode:"image"})
    }catch(e){setError(lang==="RU"?e.message:t.invalid)}
    finally{setLoading(false)}
  }
  function item([id,Icon]){
    const running=id==="trail"||id==="pet"?config[id]:active&&config.mode===id
    return <button key={id} disabled={loading} aria-pressed={page===id} onClick={()=>navigate(id)}
      className={cn("nav-item flex items-center gap-2 rounded-xl px-3 py-3 font-extrabold text-dim hover:bg-surface hover:text-cream",
        page===id&&"bg-maroon text-white hover:bg-maroon")}>
      <Icon className="shrink-0" size={21} aria-hidden/>{t[id]}
      {id==="pet"&&<span className="rounded-lg bg-ink/60 px-2 py-0.5 text-xs text-accent">{t.beta}</span>}
      {running&&<span title={t.running} aria-label={t.running} className="ml-auto size-2 shrink-0 rounded-full bg-primary"/>}
    </button>
  }
  return <div className="shell min-h-dvh" onPointerDownCapture={ripple} onKeyDownCapture={ripple}>
    <aside className="flex flex-col bg-ink">
      <div className="brand flex items-center gap-3">
        <img src="logo.png" alt="" className="size-14"/>
        <div><div className="font-black text-2xl leading-tight">FurrFX</div>
          <div className="font-extrabold text-sm text-primary">FurrOS</div></div>
      </div>
      <nav aria-label={t.effects} className="flex gap-2 grow">
        <h2 className="text-accent font-black text-sm text-balance px-3">{t.effects}</h2>
        {modes.map(item)}
        <h2 className="mt-4 text-accent font-black text-sm text-balance px-3">{t.extras}</h2>
        {[["trail",MousePointer2],["pet",Cat]].map(item)}
        <Language lang={lang} t={t} choose={chooseLang}/>
      </nav>
      <input ref={input} hidden type="file" accept=".png,.jpg,.jpeg,.gif,image/png,image/jpeg,image/gif" onChange={upload}/>
    </aside>
    <main key={page} className="page-enter w-full min-w-0 mx-auto">
      <header className="flex items-center justify-between gap-4 mb-5">
        <h1 className="text-balance text-3xl font-black leading-tight">{extra?t[page]:t.title}
          {page==="pet"&&<span className="text-accent text-base ml-3">{t.beta}</span>}</h1>
        <button disabled={!enabled&&page==="pet"&&(!pet||loading)}
          className={cn("action",enabled?"bg-accent":"bg-primary")} onClick={()=>change({[flag]:!enabled})}>
          {enabled?<><Square size={16} fill="currentColor"/>{t.stop}</>:<><Play size={17} fill="currentColor"/>{t.start}</>}
        </button>
      </header>
      {(loading||error)&&<p role="alert" className="text-pretty break-words text-accent mb-3 font-bold">{loading?t.loading:error}</p>}
      <Preview config={config} page={page} file={file} pet={pet} t={t} paused={paused} setPaused={setPaused}/>
      <section className="panel mt-5" aria-label={t.settings}>
        {page==="pet"?<>
          <div className="flex items-center gap-3">
            <div className="min-w-0 mr-auto">
              <h2 className="text-balance text-lg font-black break-words" title={pet?.description}>{pet?.name}</h2>
              <p className="text-dim truncate text-sm font-bold">{[pet?.author,t[pet?.assets_type]].filter(Boolean).join(" · ")}</p>
            </div>
            <select aria-label={t.pack} value={pet?.id||""} disabled={loading||exporting} className="max-w-1/2 rounded-xl bg-surface2 py-2 px-3 font-bold"
              onChange={e=>loadPet(e.target.value)}>
              {catalog.ids.map(id=><option key={id} value={id}>{id}</option>)}
            </select>
            <button disabled={loading||exporting} className="rounded-xl bg-surface2 p-2.5 hover:text-primary" aria-label={t.refresh} title={t.refresh}
              onClick={()=>loadPet(pet?.id,true)}><RotateCw size={18}/></button>
          </div>
          {pet?.assets_type==="grid"&&<div className="mt-3 flex flex-wrap items-center gap-3">
            <button disabled={loading||exporting} className="flex items-center gap-2 rounded-xl bg-surface2 px-3 py-2 font-extrabold text-sm hover:text-primary" onClick={exportFrames}>
              <Download size={17}/>{exporting?t.saving:t.exportFrames}
            </button>
            <span className="text-primary text-sm font-bold break-all" role="status">{saved&&t.saved+" · "+saved}</span>
          </div>}
          <p className="mt-3 text-pretty font-bold">{t.help}</p>
          <p className="mt-2 text-dim text-sm text-pretty">{t.path}</p>
          <code className="block text-primary text-sm break-all select-all">{catalog.dir}</code>
        </>:page==="image"?<>
          <div className="flex gap-3 items-center">
            <img alt="" className="size-10 object-contain" src={file.still}/>
            <span className="truncate font-bold" title={file.name}>{file.name}</span>
            <button className="flex shrink-0 items-center gap-2 ml-auto bg-surface2 px-3 py-2 rounded-xl font-extrabold hover:text-primary" disabled={loading} onClick={()=>input.current.click()}>
              <FolderOpen size={18}/>{t.file}</button>
          </div>
          <div role="group" aria-label={t.direction} className="mt-3 grid grid-cols-3 gap-2">
            {[[ "left",ArrowRight],["right",ArrowLeft],["down",ArrowDown]].map(([id,Icon])=>
              <button key={id} aria-pressed={direction===id} onClick={()=>change({direction:id})}
                className={cn("flex items-center justify-center gap-2 p-2 rounded-xl text-sm font-bold",direction===id?"bg-primary text-ink":"bg-surface2 hover:text-primary")}>
                <Icon size={17} className="shrink-0"/>{t[id]}
              </button>)}
          </div>
        </>:<ColorPicker t={t} value={page==="trail"?trailColor:color} choose={v=>change({[page==="trail"?"trailColor":"color"]:v})}/>}
        {page!=="pet"&&<div className={cn("ranges grid gap-10 py-4 mt-4 border-t border-surface2",page!=="trail"&&"grid-cols-2")}>
          {page==="trail"?<Range icon={MousePointer2} label={t.length} min={5} max={40} value={config.trailLength}
            display={String(Math.ceil(config.trailLength/(eco?2:1)))} onChange={trailLength=>change({trailLength})}/>:
            <>{page==="image" ? <Range icon={Layers} label={t.count} value={Math.ceil(density/(eco?20:10))}
              min={1} max={eco?5:10} display={String(Math.ceil(density/(eco?20:10)))}
              onChange={count=>change({density:count*(eco?20:10)})}/> :
              <Range icon={Layers} label={t.density} value={density} min={1} max={100}
                display={density+"%"} onChange={density=>change({density})}/>}
            <Range icon={Gauge} label={t.speed} value={speed} min={25} max={200}
              display={speed+"%"} onChange={speed=>change({speed})}/></>}
        </div>}
        <div className={cn("flex items-center gap-3 border-t border-surface2 pt-4",page==="pet"&&"mt-4")}>
          <Leaf size={21} className="text-dim shrink-0" aria-hidden/>
          <div>
            <label htmlFor="eco" className="font-extrabold cursor-pointer">{t.eco}</label>
            <p className="text-pretty text-sm text-dim font-semibold tabular-nums" id="eco-desc">{eco?t.low:t.high}</p>
          </div>
          <Switch.Root id="eco" checked={eco} onCheckedChange={eco=>change({eco})}
            aria-describedby="eco-desc" className="ml-auto shrink-0 bg-switch data-[state=checked]:bg-primary rounded-full p-1 w-13">
            <Switch.Thumb className="block size-5 rounded-full bg-cream data-[state=checked]:bg-ink data-[state=checked]:translate-x-6"/>
          </Switch.Root>
        </div>
      </section>
    </main>
    <ExitDialog t={t}/>
  </div>
}
createRoot(document.getElementById("root")).render(<App/>)
