// SPDX-License-Identifier: AGPL-3.0-or-later
/**
 * On the desktop the list stays in the middle while an object is open on
 * the right; the list marks that object's row. The layout provides the
 * path of the object on the right ("" when none, and always on a phone).
 */
import { createContext, useContext } from 'react'

export const SelectedPath = createContext('')

export const useSelectedPath = () => useContext(SelectedPath)
