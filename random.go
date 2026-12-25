// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package gae

import (
	"database/sql"
	"fmt"
	"math"
	"math/rand/v2"
	"time"
)

// vbaSource is for Rnd only. Each Uint64 carries one 24-bit draw in the
// high bits. Using a built-in PCG or ChaCha8 would change the sequence.
type vbaSource uint32

func (s *vbaSource) Uint64() uint64 {
	*s = (*s*0x43fd43fd + 0xc39ec3) & 0xffffff
	return uint64(*s) << 40
}

// mstd_math.Random_Reset calls Rnd(-1) before Randomize(seed). The bit
// operations follow Microsoft's VBMath.Rnd and Randomize(Double) VB6 model;
// a matching Access run is still needed to verify the runtime sequence.
func randomReset(seed int32) *rand.Rand {
	bits := math.Float32bits(-1)
	s := vbaSource((bits + (bits >> 24)) & 0xffffff)
	s.Uint64()
	hi := math.Float64bits(float64(seed)) >> 32
	s = s&0xff | vbaSource((hi^(hi>>16))&0xffff)<<8
	return rand.New(&s)
}

// Rnd returns one VBA Single after a successful random reset.
func (e *Engine) Rnd() float32 {
	return float32(e.random.Uint64()>>40) / (1 << 24)
}

func localTimer() float32 {
	now := time.Now()
	return float32(float64(now.Hour()*3600+now.Minute()*60+now.Second()) + float64(now.Nanosecond())/1e9)
}

func (e *Engine) resetForDay(result *MasterResult, opts MasterOptions) error {
	var seed sql.NullInt32
	var day int32
	err := e.DB.QueryRow(`SELECT dl_random_seed_used, dl_current_module_date FROM tkey_Mystic_Realms_game WHERE id_game = ?`, e.CurrentGame).Scan(&seed, &day)
	if err != nil {
		return err
	}
	if !seed.Valid || seed.Int32 == 0 || opts.GenerateRandomSeed {
		timer := opts.Timer
		if timer == nil {
			timer = localTimer
		}
		seed.Int32 = int32(math.Floor(float64(timer() * 100)))
		if _, err := e.DB.Exec(`UPDATE tkey_Mystic_Realms_game SET dl_random_seed_used = ? WHERE id_game = ?`, seed.Int32, e.CurrentGame); err != nil {
			return fmt.Errorf("save random seed: %w", err)
		}
	}
	e.random = randomReset(seed.Int32)
	result.Seed = new(seed.Int32)
	if err := e.appendRemark(preparation, fmt.Sprintf("Random sequence was reset with seed number %d", seed.Int32)); err != nil {
		return err
	}
	e.ModuleDate = day
	return nil
}
