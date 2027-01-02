import '@douyinfe/semi-ui-19/lib/es/react19-adapter'
import '@douyinfe/semi-ui-19/lib/es/_base/base.css'
import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import App from './App'
import './theme.css'

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <App />
  </StrictMode>,
)
