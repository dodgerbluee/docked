import { useEffect, useState } from "react";
import axios from "axios";
import { API_BASE_URL } from "../utils/api";

/** Another account's picture, or null when it has none. */
export function useUserAvatar(userId) {
  const [src, setSrc] = useState(null);
  useEffect(() => {
    let current = true;
    let url = null;
    axios
      .get(`${API_BASE_URL}/api/avatars/user/${userId}`, { responseType: "blob" })
      .then(({ status, data }) => {
        if (!current || status !== 200 || !data?.size) return;
        url = URL.createObjectURL(data);
        setSrc(url);
      })
      .catch(() => {});
    return () => {
      current = false;
      if (url) URL.revokeObjectURL(url);
    };
  }, [userId]);
  return src;
}
