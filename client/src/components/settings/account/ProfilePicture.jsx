import React, { useEffect, useRef, useState } from "react";
import PropTypes from "prop-types";
import { SettingRow } from "../../ui/Settings";
import Button from "../../ui/Button";
import ConfirmDialog from "../../ui/ConfirmDialog";
import UserAvatar from "../../ui/UserAvatar";
import AvatarPreviewModal from "../avatar/AvatarPreviewModal";
import { useAvatarCrop } from "./useAvatarCrop";
import { useAvatarUpload } from "./useAvatarUpload";
import { toast } from "../../../utils/toast";

/** The account's picture: choosing a file opens the crop dialog. */
export default function ProfilePicture({
  name,
  avatar,
  onAvatarChange,
  onRecentAvatarsChange,
  onAvatarUploaded,
}) {
  const fileRef = useRef(null);
  const [confirming, setConfirming] = useState(false);
  const crop = useAvatarCrop();
  const { resetAvatarState } = crop;
  const upload = useAvatarUpload({
    avatar,
    onAvatarChange,
    onRecentAvatarsChange,
    onAvatarUploaded,
  });

  useEffect(() => {
    if (upload.avatarSuccess) resetAvatarState();
  }, [upload.avatarSuccess, resetAvatarState]);

  const chooseFile = (event) => {
    const [file] = event.target.files;
    event.target.value = "";
    if (!file) return;
    upload.setAvatarError("");
    upload.setAvatarSuccess("");
    crop.handleAvatarFileSelect(file, (message) => toast.error(message));
  };

  return (
    <SettingRow
      title="Profile picture"
      icon={<UserAvatar src={avatar} name={name} size={48} />}
      detail="An image of up to 5 MB."
    >
      <input
        ref={fileRef}
        type="file"
        accept="image/*"
        aria-label="Choose a profile picture"
        hidden
        onChange={chooseFile}
      />
      {avatar && (
        <Button variant="ghost" size="sm" onClick={() => setConfirming(true)}>
          Remove picture
        </Button>
      )}
      <Button variant="outline" size="sm" onClick={() => fileRef.current.click()}>
        Choose picture
      </Button>
      <AvatarPreviewModal
        isOpen={crop.showPreviewModal}
        onClose={resetAvatarState}
        imageSrc={crop.avatarPreview}
        imageElement={crop.avatarImage}
        crop={crop.avatarCrop}
        zoom={crop.avatarZoom}
        pan={crop.avatarPan}
        onZoomChange={crop.setAvatarZoom}
        onPanChange={crop.setAvatarPan}
        onUpload={upload.handleAvatarUpload}
        isUploading={upload.avatarUploading}
        error={upload.avatarError}
      />
      <ConfirmDialog
        isOpen={confirming}
        onClose={() => setConfirming(false)}
        onConfirm={upload.handleDeleteAvatar}
        title="Remove your picture?"
        message="Your initial is shown instead."
        confirmText="Remove picture"
        busyText="Removing…"
      />
    </SettingRow>
  );
}

ProfilePicture.propTypes = {
  name: PropTypes.string.isRequired,
  avatar: PropTypes.string,
  onAvatarChange: PropTypes.func.isRequired,
  onRecentAvatarsChange: PropTypes.func,
  onAvatarUploaded: PropTypes.func,
};
