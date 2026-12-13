# SPDX-License-Identifier: AGPL-3.0-or-later
## Author: iamteedoh
## Name of Program: musicGUI YouTube Music search
## Date Created: 2026-12-12
## Description: Read public metadata for songs, playlists and user-supplied video IDs.

import json
import sys
import threading
from concurrent.futures import ThreadPoolExecutor

try:
    from ytmusicapi import YTMusic
except ImportError:
    sys.exit(3)


worker = threading.local()


def track_details(video_id):
    if not hasattr(worker, "client"):
        worker.client = YTMusic()
    song = worker.client.get_song(video_id)
    info = song.get("videoDetails") or {}
    status = song.get("playabilityStatus", {}).get("status")
    if status != "OK" or info.get("videoId") != video_id or info.get("isLive"):
        return None
    return {
        "id": video_id,
        "title": info.get("title"),
        "artist": info.get("author"),
        "duration": int(info.get("lengthSeconds") or 0),
    }


def main():
    query = sys.stdin.buffer.read().decode("utf-8")
    mode = sys.argv[1]
    if mode == "tracks":
        ids = list(dict.fromkeys(query.splitlines()))
        with ThreadPoolExecutor(max_workers=4) as pool:
            for track in pool.map(track_details, ids):
                if track:
                    print(json.dumps(track))
        return
    playlist_title = None
    if mode == "playlist":
        playlist = YTMusic().get_playlist(query, limit=250)
        songs = playlist["tracks"][:250]
        playlist_title = playlist.get("title")
    else:
        songs = YTMusic().search(query, filter="songs", limit=20)[:20]
    for song in songs:
        if not song.get("videoId") or song.get("isAvailable") is False:
            continue
        artists = [artist["name"] for artist in song.get("artists") or [] if artist.get("name")]
        covers = song.get("thumbnails") or []
        print(json.dumps({
            "id": song["videoId"],
            "playlist_title": playlist_title,
            "title": song.get("title"),
            "artist": ", ".join(artists),
            "album": (song.get("album") or {}).get("name"),
            "duration": song.get("duration_seconds"),
            "thumbnail": covers[-1].get("url") if covers else None,
        }))


if __name__ == "__main__":
    main()
