import React, { useCallback, useEffect, useId, useMemo, useRef, useState } from "react";
import { createPortal } from "react-dom";
import PropTypes from "prop-types";
import { X } from "lucide-react";
import Button from "./Button";
import DiscardDialog from "./DiscardDialog";
import { ModalContext } from "../../contexts/ModalContext";
import { lockScroll, unlockScroll } from "../../utils/scrollLock";
import { registerUnsavedForm } from "../../utils/unsavedForms";
import { useDialogSemantics } from "../../hooks/useDialogSemantics";
import styles from "./Modal.module.css";

/**
 * Modal Component
 * The shell of every dialog. Close, Escape, the backdrop and a Cancel button
 * (useModal().requestClose) all take one path: nothing happens while a save is
 * running, and unsaved changes are asked about first.
 */
const Modal = React.memo(function Modal({
  isOpen,
  onClose,
  title,
  description,
  children,
  size = "md",
  isDirty = false,
  isBusy = false,
  showCloseButton = true,
  className = "",
  contentClassName = "",
  overlayClassName = "",
  nonBlocking = false,
  zIndex,
  ...props
}) {
  const modalRef = useRef(null);
  const pressStartedOutside = useRef(false);
  const titleId = useId();
  const descriptionId = useId();
  const [askDiscard, setAskDiscard] = useState(false);
  const onCloseRef = useRef(onClose);
  useEffect(() => {
    onCloseRef.current = onClose;
  }, [onClose]);

  useEffect(() => {
    if (isOpen && !nonBlocking) {
      lockScroll();
      return () => unlockScroll();
    }
  }, [isOpen, nonBlocking]);

  useEffect(() => {
    if (!isOpen || !isDirty) {
      setAskDiscard(false);
      return undefined;
    }
    return registerUnsavedForm(() => onCloseRef.current());
  }, [isOpen, isDirty]);

  const requestClose = useCallback(() => {
    if (isBusy) return;
    if (isDirty) setAskDiscard(true);
    else onCloseRef.current();
  }, [isBusy, isDirty]);

  useDialogSemantics(modalRef, { isOpen, onClose: requestClose, nonBlocking });

  const context = useMemo(() => ({ requestClose, isBusy }), [requestClose, isBusy]);

  if (!isOpen) return null;

  // A press that starts in a field and ends on the backdrop is a text
  // selection, not a wish to leave.
  const backdropHandlers = {
    onMouseDown: (e) => {
      pressStartedOutside.current = e.target === e.currentTarget;
    },
    onClick: (e) => {
      if (e.target === e.currentTarget && pressStartedOutside.current) requestClose();
    },
  };

  const overlayClass = [styles.overlay, overlayClassName, nonBlocking && styles.nonBlocking]
    .filter(Boolean)
    .join(" ");

  // Render modal using portal to document.body to avoid positioning issues
  return createPortal(
    <div className={overlayClass} style={zIndex ? { zIndex } : undefined} {...backdropHandlers}>
      {/* A non-blocking overlay lets the page through, so this layer catches the press. */}
      {nonBlocking && <div className={styles.backdrop} {...backdropHandlers} />}
      <div
        ref={modalRef}
        className={`${styles.modal} ${styles[size] || styles.md} ${className}`}
        role="dialog"
        aria-modal={!nonBlocking}
        aria-labelledby={title ? titleId : undefined}
        aria-describedby={description ? descriptionId : undefined}
        aria-busy={isBusy}
        tabIndex={-1}
        {...props}
      >
        {(title || showCloseButton) && (
          <div className={styles.header}>
            <div className={styles.heading}>
              {title && (
                <h2 id={titleId} className={styles.title}>
                  {title}
                </h2>
              )}
              {description && (
                <p id={descriptionId} className={styles.description}>
                  {description}
                </p>
              )}
            </div>
            {showCloseButton && (
              <Button
                variant="ghost"
                size="sm"
                onClick={requestClose}
                disabled={isBusy}
                className={styles.closeButton}
                icon={X}
                aria-label="Close"
              />
            )}
          </div>
        )}
        <div className={`${styles.content} ${contentClassName}`}>
          <ModalContext.Provider value={context}>{children}</ModalContext.Provider>
        </div>
      </div>
      {isDirty && (
        <DiscardDialog
          isOpen={askDiscard}
          onKeepEditing={() => setAskDiscard(false)}
          onDiscard={() => {
            setAskDiscard(false);
            onCloseRef.current();
          }}
        />
      )}
    </div>,
    document.body
  );
});

Modal.propTypes = {
  isOpen: PropTypes.bool.isRequired,
  onClose: PropTypes.func.isRequired,
  title: PropTypes.node,
  description: PropTypes.node,
  children: PropTypes.node.isRequired,
  size: PropTypes.oneOf(["sm", "md", "lg", "xl"]),
  isDirty: PropTypes.bool,
  isBusy: PropTypes.bool,
  showCloseButton: PropTypes.bool,
  className: PropTypes.string,
  contentClassName: PropTypes.string,
  overlayClassName: PropTypes.string,
  nonBlocking: PropTypes.bool,
  zIndex: PropTypes.number,
};

export default Modal;
