package analysis

import (
	"encoding/binary"
	"fmt"
	"math"
)

// ExtractCameraFrames extracts per-entity AIM samples.
// Signature: [0xa5b2f3a5][u32 1][f32][u32 2][qx qy qz qw].
//
// Pass 1 (H-209, validated on 20 rounds / 12 matches): "A5B2F3A5 01000000 f32"
// is the [hash][u32 1][f32] item of a P packet (S&8) and "02000000 + quat" is
// the player D group with mask 2, whose bit 1 is the aim quaternion of the
// entity of the SAME record (yaw matches that entity's transform: median
// 0.01 deg). The sample is attributed to the record that contains it; it is not
// the recording player's camera. The f32 of the item is not the pitch.
func ExtractCameraFrames(data []byte, tracks []*internalTrack) {
	if len(data) < 100 {
		return
	}

	trackMap := make(map[uint32]*internalTrack)
	for _, tr := range tracks {
		trackMap[tr.EntityID] = tr
	}

	for i := 16; i+16 <= len(data); i += 4 {
		if u32(data, i-4) != 0x00000002 {
			continue
		}
		if u32(data, i-12) != 0x00000001 {
			continue
		}
		if u32(data, i-16) != 0xa5b2f3a5 {
			continue
		}

		qx := f32(data, i)
		qy := f32(data, i+4)
		qz := f32(data, i+8)
		qw := f32(data, i+12)

		if !isUnitQuat(qx, qy, qz, qw) {
			continue
		}

		// The sample belongs to the record that contains it.
		camEntityID, ok := recordEntityAt(data, i-16)
		if !ok {
			continue
		}
		if camEntityID == 0 {
			continue
		}

		tr, ok := trackMap[camEntityID]
		if !ok {
			// Create new track for this camera entity
			hex := fmt.Sprintf("%02x %02x %02x %02x",
				byte(camEntityID), byte(camEntityID>>8),
				byte(camEntityID>>16), byte(camEntityID>>24))
			tr = &internalTrack{
				EntityID:  camEntityID,
				EntityHex: hex,
				TeamIndex: -1,
			}
			trackMap[camEntityID] = tr
			tracks = append(tracks, tr)
		}

		rawYaw := calcYawFull(qx, qy, qz, qw)
		pitchDeg := calcPitch(qx, qy, qz, qw)

		var lastX, lastY, lastZ, lastYaw float32
		if len(tr.Frames) > 0 {
			last := tr.Frames[len(tr.Frames)-1]
			lastX, lastY, lastZ, lastYaw = last.X, last.Y, last.Z, last.YawDeg
		}
		yaw := unwrapYaw(lastYaw, rawYaw)

		pf := PosFrame{
			Offset:   int64(i),
			EntityID: camEntityID,
			X:        lastX,
			Y:        lastY,
			Z:        lastZ,
			Qx:       qx,
			Qy:       qy,
			Qz:       qz,
			Qw:       qw,
			YawDeg:   yaw,
			PitchDeg: pitchDeg,
			IsCamera: true,
		}
		tr.Frames = append(tr.Frames, pf)
	}
}

// FilterCameraFrames removes camera frames from non-player entities
// (gadgets, weapons, barricades, projectiles). Only players and drones keep them.
func FilterCameraFrames(tracks []*internalTrack) {
	for _, tr := range tracks {
		if tr.EntityID>>24 >= 0xF0 {
			continue // player entities keep camera frames
		}
		if tr.SpawnCounter == 154 {
			continue // drones keep camera frames
		}
		// Strip camera frames from everything else
		n := 0
		for _, f := range tr.Frames {
			if !f.IsCamera {
				tr.Frames[n] = f
				n++
			}
		}
		tr.Frames = tr.Frames[:n]
	}
}

// recordEntityAt returns the entity ref of the replication record
// ([ref u64][size u32][archetype 0xFE85736x][body]) that contains offset off.
func recordEntityAt(data []byte, off int) (uint32, bool) {
	lo := off - 65536
	if lo < 12 {
		lo = 12
	}
	for j := off - 4; j >= lo; j-- {
		if j+4 > len(data) {
			continue
		}
		if data[j+1] == 0x73 && data[j+2] == 0x85 && data[j+3] == 0xFE && data[j] >= 0x60 && data[j] <= 0x63 {
			size := int(binary.LittleEndian.Uint32(data[j-4 : j]))
			if off < j+size {
				return binary.LittleEndian.Uint32(data[j-12 : j-8]), true
			}
			return 0, false
		}
	}
	return 0, false
}

// ensure math is used
var _ = math.Pi
