package com.example.antipatterns;

import java.util.List;
import java.util.function.Supplier;

class AntiPatterns {
    static final int TIMEOUT_MS = 4500;

    int tooManyParams(int a, int b, int c, int d, int e, int f) {
        return a + b + c + d + e + f;
    }

    int enoughParams(int a, int b, int c, int d, int e) {
        return a + b + c + d + e;
    }

    String manyReturns(int x) {
        if (x < 0) return "negative";
        if (x == 0) return "zero";
        if (x == 1) return "one";
        return "many";
    }

    // The returns of the lambda and of the anonymous class are not its own
    Supplier<String> fewReturns(boolean flag) {
        if (flag) return () -> { return "lambda"; };
        Supplier<String> other = new Supplier<>() {
            public String get() {
                return "class";
            }
        };
        return other;
    }

    int magicNumbers(int count) {
        final int batch = 250;
        int MAX_RETRIES = 3;
        final int scaled = count * 77;
        long day = 86_400L;
        int mask = 0xFF;
        double rate = 2.5;
        return batch + MAX_RETRIES + scaled;
    }

    double commonNumbers(int count) {
        return count + 1L + 0.0f + 1.0d - 0;
    }

    int deepNesting(List<Integer> items) {
        int total = 0;
        for (int i : items) {
            if (i > 0) {
                while (total < i) {
                    try {
                        if (total == 1) {
                            total++;
                        }
                    } finally {
                        total++;
                    }
                }
            }
        }
        return total;
    }

    int shallowNesting(List<Integer> items) {
        for (int i : items) {
            if (i > 0) {
                switch (i) {
                    case 1:
                        if (items.isEmpty()) return i;
                    default:
                }
            }
        }
        return 0;
    }
}
