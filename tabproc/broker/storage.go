package broker

import "browser/profile"

// StorageKey derives persistent storage authority from this tab's live tree.
func (d *Docs) StorageKey(id DocID) (profile.StorageKey, bool) {
	key, part, ok := d.CoordinationKey(id)
	return key, ok && part == key.TopSite
}

// CoordinationKey also carries the cross-site ancestor partition bit. No
// origin, partition or namespace supplied by the child is accepted.
func (d *Docs) CoordinationKey(id DocID) (profile.StorageKey, string, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	doc, ok := d.docs[id]
	if !ok || doc.Sandbox {
		return profile.StorageKey{}, "", false
	}
	top, ok := d.docs[doc.Top]
	key := profile.StorageKey{Origin: doc.Origin, TopSite: profile.SiteOf(top.Origin)}
	if !ok || top.Sandbox || !key.Valid() {
		return profile.StorageKey{}, "", false
	}
	part := key.TopSite
	for cur, n := doc, 0; ; n++ {
		if n >= MaxDocs || cur.Sandbox || cur.Origin == "" || cur.Origin == "null" {
			return profile.StorageKey{}, "", false
		}
		if profile.SiteOf(doc.Origin) == key.TopSite && profile.SiteOf(cur.Origin) != key.TopSite {
			part = key.TopSite + "\x00cross-site-ancestor"
		}
		if cur.ID == top.ID {
			break
		}
		var exists bool
		cur, exists = d.docs[cur.Parent]
		if !exists {
			return profile.StorageKey{}, "", false
		}
	}
	return key, part, true
}
