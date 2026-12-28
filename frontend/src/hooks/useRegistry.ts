import { useCallback, useEffect, useRef, useState } from 'react'

import { fetchCatalogue } from '../lib/api'
import { HAS_BACKEND } from '../lib/env'
import { DEFAULT_DATASET_REPO_ID, DEFAULT_REVISION, fetchGlobalIndex } from '../lib/hf'
import { buildRegistryView } from '../lib/registry'

import type { RegistryView } from '../types/registry'

interface UseRegistryOptions {
  repoId?: string
  revision?: string
}

export function useRegistry(options: UseRegistryOptions = {}) {
  const repoId = options.repoId ?? DEFAULT_DATASET_REPO_ID
  const revision = options.revision ?? DEFAULT_REVISION

  const [data, setData] = useState<RegistryView | null>(null)
  const [isLoading, setIsLoading] = useState(true)
  const [error, setError] = useState<string | null>(null)

  const loading = useRef<AbortController | null>(null)

  const load = useCallback(
    async () => {
      // Only the newest answer counts: an older one could arrive later.
      loading.current?.abort()
      loading.current = new AbortController()
      const { signal } = loading.current

      try {
        const index = HAS_BACKEND
          ? await fetchCatalogue(signal)
          : await fetchGlobalIndex(repoId, revision, signal)
        setData(buildRegistryView(index, repoId, revision))
      } catch (unknownError) {
        if (signal.aborted) {
          return
        }

        const message =
          unknownError instanceof Error
            ? unknownError.message
            : 'An unknown error occurred while loading the index.'

        setError(message)
      } finally {
        if (!signal.aborted) {
          setIsLoading(false)
        }
      }
    },
    [repoId, revision],
  )

  const refresh = useCallback(() => {
    setIsLoading(true)
    setError(null)
    return load()
  }, [load])

  useEffect(() => {
    void load()

    return () => loading.current?.abort()
  }, [load])

  return {
    data,
    error,
    isLoading,
    refresh,
    repoId,
    revision,
  }
}
