import {build} from "esbuild"
import {cp,copyFile} from "node:fs/promises"
await cp("assets","../dist",{recursive:true})
await copyFile("index.html","../dist/index.html")
await build({entryPoints:["app.jsx"],outfile:"../dist/app.js",bundle:true,minify:true,jsx:"automatic",target:"es2021",legalComments:"linked"})
