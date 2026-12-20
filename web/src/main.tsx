import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import { App } from './app/App'
import './i18n'
import './index.css'
import { initNative } from './native'

const root = document.getElementById('root')
if (!root) throw new Error('missing #root element')

initNative()

createRoot(root).render(
  <StrictMode>
    <App />
  </StrictMode>,
)
