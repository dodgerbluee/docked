import { createContext, useContext } from "react";

/** How a form inside a modal closes it: the same path as Escape and Close. */
export const ModalContext = createContext({ requestClose: () => {}, isBusy: false });

export const useModal = () => useContext(ModalContext);
