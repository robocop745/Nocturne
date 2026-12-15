import { createContext } from 'svelte';
import type { User } from './catalog';

export const [getSession, setSession] = createContext<() => User | null>();
