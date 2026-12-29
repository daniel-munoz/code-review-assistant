package com.example.complex;

import java.util.List;

class Complex {
    // 1 + if + && + for + ternary + while + do + catch + ||
    int branches(List<Integer> items, boolean flag) {
        int total = 0;
        if (flag && !items.isEmpty()) {
            total++;
        }
        for (int item : items) {
            total += item > 0 ? item : 0;
        }
        while (total < 0) {
            total++;
        }
        do {
            total--;
        } while (total > 1 || flag);
        try {
            total++;
        } catch (IllegalStateException e) {
            total = 0;
        }
        return total;
    }

    // 1 + two groups: labels that share a body are one path, default is none
    int oldSwitch(int x) {
        switch (x) {
            case 0:
            case 1:
                return 0;
            case -1:
                return 1;
            default:
                return x;
        }
    }

    // 1 + two rules + the && of the guard
    int newSwitch(Object o) {
        return switch (o) {
            case String s when s.isEmpty() && o != null -> 0;
            case Integer i -> i;
            case null, default -> 1;
        };
    }
}
