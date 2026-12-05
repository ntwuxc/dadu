import asyncify from '@jitl/quickjs-singlefile-browser-release-asyncify'
import { newQuickJSAsyncWASMModuleFromVariant, type QuickJSAsyncContext } from 'quickjs-emscripten-core'
import brythonSource from 'brython/brython.js?raw'
import stdlibSource from 'brython/brython_stdlib.js?raw'
import unicodeData from 'brython/unicode.txt?raw'

const send = self.postMessage.bind(self)
let answerPrompt: ((answer: string | null) => void) | undefined

self.onmessage = ({ data }) => {
  if (data.type === 'run') {
    void run(data.code)
  } else if (data.type === 'prompt-reply') {
    answerPrompt?.(data.answer)
  }
}

async function run(source: string) {
  let remaining = 1024 * 1024
  const streams = {
    stdout: { buffer: '', lastFlush: 0 },
    stderr: { buffer: '', lastFlush: 0 },
  }

  function flush(type: keyof typeof streams) {
    const stream = streams[type]
    if (!stream.buffer) return
    send({ type, text: stream.buffer })
    stream.buffer = ''
    stream.lastFlush = performance.now()
  }

  function write(type: keyof typeof streams, text: string) {
    if (remaining <= 0 || !text) return
    const chunk = text.slice(0, remaining)
    remaining -= chunk.length
    const stream = streams[type]
    stream.buffer += chunk
    if (stream.buffer.length >= 8192 || performance.now() - stream.lastFlush >= 30 || stream.lastFlush === 0) {
      flush(type)
    }
    if (remaining === 0) {
      flush('stdout')
      flush('stderr')
      send({ type: 'stderr', text: '\n[输出已截断]\n' })
    }
  }

  let vm: QuickJSAsyncContext | undefined
  let traceback = ''
  try {
    const engine = await newQuickJSAsyncWASMModuleFromVariant(asyncify)
    vm = engine.newContext()
    const context = vm
    const expose = (name: string, handle: ReturnType<typeof context.newFunction>) => {
      context.setProp(context.global, name, handle)
      handle.dispose()
    }

    // Asyncify suspends the worker's JS stack while the student's page shows
    // its native dialog. Brython's synchronous input() remains untouched.
    expose('prompt', context.newAsyncifiedFunction('prompt', async (message) => {
      const text = context.getString(message)
      flush('stdout')
      flush('stderr')
      const answer = await new Promise<string | null>((resolve) => {
        answerPrompt = resolve
        send({ type: 'prompt', text })
      })
      answerPrompt = undefined
      return answer === null ? context.null : context.newString(answer)
    }))
    expose('daduWrite', context.newFunction('daduWrite', (type, value) => {
      write(context.getString(type) === 'stderr' ? 'stderr' : 'stdout', context.getString(value))
    }))
    expose('daduError', context.newFunction('daduError', (value) => {
      traceback = context.getString(value)
    }))
    expose('formatBrythonDate', context.newFunction('formatBrythonDate', (locale, zone, millis) =>
      context.newString(new Intl.DateTimeFormat(context.getString(locale), {
        timeZoneName: context.getString(zone) as 'short' | 'long',
      }).format(context.getNumber(millis)))))
    expose('parseBrythonURL', context.newFunction('parseBrythonURL', (value, base) => {
      const parsed = new URL(context.getString(value),
        context.typeof(base) === 'undefined' ? undefined : context.getString(base))
      const { href, protocol, host, hostname, port, pathname, search, hash, origin } = parsed
      return context.newString(JSON.stringify({ href, protocol, host, hostname, port, pathname, search, hash, origin }))
    }))
    expose('atob', context.newFunction('atob', (value) => context.newString(atob(context.getString(value)))))
    expose('btoa', context.newFunction('btoa', (value) => context.newString(btoa(context.getString(value)))))
    expose('daduSource', context.newString(source))

    async function evaluate(code: string, filename: string) {
      const result = await context.evalCodeAsync(code, filename)
      if (result.error) {
        const error = context.dump(result.error)
        result.error.dispose()
        throw new Error(error?.message ?? String(error))
      }
      result.value.dispose()
    }

    await evaluate(`
var self = globalThis
var location = ${JSON.stringify({
  href: self.location.href,
  origin: self.location.origin,
  pathname: self.location.pathname,
  protocol: self.location.protocol,
})}
var WorkerGlobalScope = function () {}
var WorkerNavigator = function () {}
var navigator = new WorkerNavigator()
navigator.language = ${JSON.stringify(navigator.language)}
var importScripts = function () {}
var Event = class Event {}
var performance = { now: () => Date.now() }
var Intl = {
  DateTimeFormat: function (locale, options) {
    this.format = (date) => formatBrythonDate(locale, options.timeZoneName, date.valueOf())
  }
}
var URL = class URL {
  constructor(value, base) { Object.assign(this, JSON.parse(parseBrythonURL(value, base))) }
  toString() { return this.href }
}
var console = { log() {}, debug() {}, warn() {}, error() {} }
`, 'worker-environment.js')
    await evaluate(brythonSource, 'brython.js')
    await evaluate(stdlibSource, 'brython_stdlib.js')
    await evaluate(`
__BRYTHON__.unicodedb = ${JSON.stringify(unicodeData)}
brython({ indexedDB: false, static_stdlib_import: false, pythonpath: [], debug: 0 })
__BRYTHON__.file_cache["<课堂代码>"] = daduSource
__BRYTHON__.handle_error = (error) => { throw error }
try {
  __BRYTHON__.runPythonSource(${JSON.stringify(pythonBootstrap)}, "dadu")
} catch (error) {
  daduError(__BRYTHON__.error_trace(__BRYTHON__.exception(error)))
}
`, 'classroom-run.js')
  } catch (error) {
    traceback = error instanceof Error ? error.message : String(error)
  } finally {
    vm?.dispose()
    flush('stdout')
    flush('stderr')
    send({ type: 'done', traceback })
  }
}

const pythonBootstrap = `
import sys
from browser import self

class Output:
    def __init__(self, stream):
        self.stream = stream

    def write(self, text):
        self_write(self.stream, text)
        return len(text)

    def flush(self):
        pass

self_write = self.daduWrite
sys.stdout = Output("stdout")
sys.stderr = Output("stderr")
try:
    source = self.daduSource
    exec(compile(source, "<课堂代码>", "exec"), {"__name__": "__main__"})
except SystemExit as error:
    if error.code is not None and error.code != 0:
        self.daduError(f"SystemExit: {error.code}")
`
