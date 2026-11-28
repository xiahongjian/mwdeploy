import { createContext, useCallback, useContext, useEffect, useMemo, useState } from 'react'
import type { ReactNode } from 'react'
import { api, TOKEN_KEY } from '../api/client'
import type { LoginResponse, MeResponse, User } from '../api/types'

interface AuthState {
  user: User | null
  permissions: string[]
  loading: boolean
  login: (username: string, password: string) => Promise<void>
  logout: () => void
  hasPermission: (perm: string) => boolean
}

const AuthContext = createContext<AuthState>({
  user: null,
  permissions: [],
  loading: true,
  login: async () => undefined,
  logout: () => undefined,
  hasPermission: () => false,
})

export function AuthProvider({ children }: { children: ReactNode }) {
  const [user, setUser] = useState<User | null>(null)
  const [permissions, setPermissions] = useState<string[]>([])
  const [loading, setLoading] = useState(true)

  useEffect(() => {
    const token = localStorage.getItem(TOKEN_KEY)
    if (!token) {
      setLoading(false)
      return
    }
    api
      .get<MeResponse>('/auth/me')
      .then((res) => {
        setUser(res.data.user)
        setPermissions(res.data.permissions)
      })
      .catch(() => {
        localStorage.removeItem(TOKEN_KEY)
      })
      .finally(() => setLoading(false))
  }, [])

  const login = useCallback(async (username: string, password: string) => {
    const res = await api.post<LoginResponse>('/auth/login', { username, password })
    localStorage.setItem(TOKEN_KEY, res.data.token)
    setUser(res.data.user)
    const me = await api.get<MeResponse>('/auth/me')
    setPermissions(me.data.permissions)
  }, [])

  const logout = useCallback(() => {
    api.post('/auth/logout').catch(() => undefined)
    localStorage.removeItem(TOKEN_KEY)
    setUser(null)
    setPermissions([])
  }, [])

  const hasPermission = useCallback(
    (perm: string) => permissions.includes(perm),
    [permissions],
  )

  const value = useMemo<AuthState>(
    () => ({ user, permissions, loading, login, logout, hasPermission }),
    [user, permissions, loading, login, logout, hasPermission],
  )

  return <AuthContext.Provider value={value}>{children}</AuthContext.Provider>
}

export function useAuth() {
  return useContext(AuthContext)
}
