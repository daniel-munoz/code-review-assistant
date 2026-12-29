package com.example.sample;

import java.util.*;
import static com.example.util.Strings.pad;

/**
 * A small shop.
 */
public class Sample {
    private static final int LIMIT = 500;

    private final int size;

    public Sample(int size) {
        this.size = size;
    }

    public int add(int a, int b) {
        return a + b;
    }

    // Varargs count as one parameter
    void log(String format, Object... args) {
        System.out.println(pad(String.format(format, args)));
    }

    interface Store {
        void save(String item);

        default boolean isEmpty() {
            return true;
        }
    }

    enum Level {
        LOW {
            @Override
            int weight() {
                return 0;
            }
        },
        HIGH;

        Level() {
        }

        int weight() {
            return 1;
        }
    }

    record Point(int x, int y) {
        Point {
            if (x < 0) {
                throw new IllegalArgumentException();
            }
        }

        double length() {
            return Math.sqrt(x * x + y * y);
        }
    }
}
