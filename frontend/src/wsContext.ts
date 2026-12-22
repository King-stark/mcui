import { createContext, useContext } from 'react';

export const WsStatusContext = createContext<boolean>(false);

export function useWsConnected(): boolean {
  return useContext(WsStatusContext);
}
